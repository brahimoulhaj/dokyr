package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"

	"panel/internal/dokploy"
	"panel/internal/proxy"
	"panel/internal/store"
)

const maxDokployImport = 8 << 20

type dokployAppJSON struct {
	ID            string             `json:"id,omitempty"`
	ProjectID     string             `json:"project_id,omitempty"` // of this panel, once imported
	ProjectName   string             `json:"project_name"`
	Kind          string             `json:"kind"` // application, compose, postgres, mysql, mariadb, mongo, redis
	Name          string             `json:"name"`
	Status        string             `json:"status"` // new (dry run), created, or exists
	SourceType    string             `json:"source_type"`
	Image         string             `json:"image,omitempty"`
	GitRepository string             `json:"git_repository,omitempty"`
	GitBranch     string             `json:"git_branch,omitempty"`
	Builder       string             `json:"builder,omitempty"`
	Registry      string             `json:"registry,omitempty"`
	Port          int                `json:"port"`
	Web           bool               `json:"web"`
	Source        string             `json:"source"`    // names this service in sources, and in a copy
	Copy          *databaseCopyJSON  `json:"copy"`      // null when it cannot become a managed database
	Service       string             `json:"service"`   // what to stop at cutover: Dokploy's Swarm service, or the Compose project
	Variables     []string           `json:"variables"` // names only
	Volumes       []string           `json:"volumes"`   // Docker volumes or bind sources reused
	Ports         []store.AppPort    `json:"ports"`
	Aliases       []string           `json:"aliases"`
	Domains       []string           `json:"domains"`
	Routes        []dokployRouteJ    `json:"routes"`
	Redirects     []dokployRedirectJ `json:"redirects"`
}

type dokployRouteJ struct {
	Hostname string `json:"hostname"`
	Path     string `json:"path"`
	Status   string `json:"status"` // created, exists, or skipped
}

type dokployRedirectJ struct {
	Hostname string `json:"hostname"`
	Target   string `json:"target"`
	Status   string `json:"status"` // created, exists, or skipped
}

type dokployResultJSON struct {
	Projects []dokploy.ProjectSummary `json:"projects"`
	Apps     []dokployAppJSON         `json:"apps"`
	Notes    []dokploy.Note           `json:"notes"`
}

// dokploySource is where a request reads Dokploy from: a live server, or a snapshot of one.
// The API key is used for the request only, and never stored.
type dokploySource struct {
	URL         string            `json:"url"`
	APIKey      string            `json:"api_key"`
	InsecureTLS bool              `json:"insecure_tls"`
	Snapshot    *dokploy.Snapshot `json:"snapshot"`
}

// readDokployJSON is readJSON with room for a snapshot.
func readDokployJSON(w http.ResponseWriter, r *http.Request, in any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDokployImport))
	dec.DisallowUnknownFields()
	if err := dec.Decode(in); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the import payload must be at most 8 MiB")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "request body must be valid JSON")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "request body must hold a single JSON object")
		return false
	}
	return true
}

// dokploySnapshot reads the projects and services asked for, or answers the request with
// why it cannot and reports false. sources are values of App.Source; none means all.
func (s *Server) dokploySnapshot(w http.ResponseWriter, r *http.Request, in dokploySource, projectIDs, sources []string) (dokploy.Snapshot, bool) {
	ctx := r.Context()
	if in.Snapshot != nil {
		return in.Snapshot.Only(sources), true
	}
	if strings.TrimSpace(in.URL) == "" || strings.TrimSpace(in.APIKey) == "" {
		invalid(w, "provide either url and api_key for a live Dokploy server, or snapshot")
		return dokploy.Snapshot{}, false
	}
	// The panel would make the request from inside the server's own network.
	if u, err := url.Parse(strings.TrimSpace(in.URL)); err == nil && u.Host != "" && !s.mayReach(w, r, u.Host) {
		return dokploy.Snapshot{}, false
	}
	if !in.InsecureTLS && s.sendsKeyInClear(ctx, in.URL) {
		invalid(w, "a public http:// address would send the API key unencrypted; use https://, or set insecure_tls to accept that")
		return dokploy.Snapshot{}, false
	}
	opts := dokploy.FetchOptions{ProjectIDs: projectIDs, Sources: sources, InsecureTLS: in.InsecureTLS, HTTPClient: s.dokployHTTP}
	if !isAdmin(userFrom(ctx)) {
		// The name may resolve to another address now than it did for mayReach.
		opts.AllowAddr = func(a netip.Addr) error {
			if internalAddr(a) {
				return errors.New("refusing to connect to an address inside the server's own network")
			}
			return nil
		}
	}
	snap, err := dokploy.Fetch(ctx, in.URL, in.APIKey, opts)
	if err != nil {
		writeError(w, http.StatusBadGateway, "dokploy_error", err.Error())
		return dokploy.Snapshot{}, false
	}
	return snap, true
}

// handleImportDokploy pulls projects, applications, databases, Compose stacks, mounts, ports, domains and
// redirects from a Dokploy server (via url + api_key) or an exported JSON snapshot and
// imports them into the target Dokyr project as stopped apps so an in-place same-VPS
// switch can reuse Docker volumes and internal service names.
//
// With dry_run nothing is created. With routes, each app's domains and host redirects
// are created and applied to Caddy (run this step at cutover once Traefik releases 80/443).
func (s *Server) handleImportDokploy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		dokploySource
		ProjectIDs []string `json:"project_ids"`
		Sources    []string `json:"sources"` // only these services, by the source a dry run gave them
		DryRun     bool     `json:"dry_run"`
		Routes     bool     `json:"routes"`
	}
	if !readDokployJSON(w, r, &in) {
		return
	}
	// Left out means every service; an empty list is a selection that came out empty.
	if in.Sources != nil && len(in.Sources) == 0 {
		invalid(w, "sources is empty; name at least one service, or leave it out to import them all")
		return
	}

	ctx := r.Context()
	p, err := s.store.GetProject(ctx, r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}

	snap, ok := s.dokploySnapshot(w, r, in.dokploySource, in.ProjectIDs, in.Sources)
	if !ok {
		return
	}

	existing, err := s.store.ListApps(ctx, p.ID)
	if err != nil {
		s.internal(w, "list apps", err)
		return
	}
	imported, err := s.store.ImportedApps(ctx, p.ID)
	if err != nil {
		s.internal(w, "list imported apps", err)
		return
	}
	have := dokploy.Existing{Imported: map[string]string{}}
	for _, a := range existing {
		have.Names = append(have.Names, a.Name)
	}
	for source, a := range imported {
		have.Imported[source] = a.Name
	}

	databases, copied, err := s.copiedDatabases(ctx)
	if err != nil {
		s.internal(w, "list copied databases", err)
		return
	}

	result, err := dokploy.Convert(snap, in.ProjectIDs, have)
	if err != nil {
		invalid(w, err.Error())
		return
	}

	registries, err := s.store.ListRegistries(ctx)
	if err != nil {
		s.internal(w, "list registries", err)
		return
	}
	registryFor := map[string]store.Registry{}
	for _, reg := range registries {
		if _, ok := registryFor[reg.Server]; !ok {
			registryFor[reg.Server] = reg
		}
	}
	for i := range result.Apps {
		if result.Apps[i].Input.SourceType == store.SourceImage {
			if reg, ok := registryFor[store.ImageServer(result.Apps[i].Input.Image)]; ok {
				result.Apps[i].Input.RegistryID = reg.ID
			}
		}
	}

	out := dokployResultJSON{
		Projects: result.Projects,
		Apps:     []dokployAppJSON{},
		Notes:    append([]dokploy.Note{}, result.Notes...),
	}
	apps := make([]dokploy.App, 0, len(result.Apps)) // those out.Apps lists, in its order
	for _, app := range result.Apps {
		item := dokployAppJSON{
			ProjectName:   app.ProjectName,
			Kind:          app.Kind,
			Name:          app.Input.Name,
			Status:        "new",
			SourceType:    app.Input.SourceType,
			Image:         app.Input.Image,
			GitRepository: app.Input.Git.Repository,
			GitBranch:     app.Input.Git.Branch,
			Builder:       app.Input.Git.Builder,
			Port:          app.Input.Port,
			Web:           app.Web,
			Source:        app.Source,
			Service:       app.Service,
			Variables:     []string{},
			Volumes:       []string{},
			Ports:         append([]store.AppPort{}, app.Input.Ports...),
			Aliases:       append([]string{}, app.Input.Aliases...),
			Domains:       []string{},
			Routes:        []dokployRouteJ{},
			Redirects:     []dokployRedirectJ{},
		}
		if app.Database != nil && (app.Kind == "postgres" || app.Kind == "redis") {
			item.Copy = s.databaseCopy(app.Input.Image, app.Input.Name, app.Database.DatabaseName, app.Database.DatabaseUser, p.ID, app.Source, databases, copied)
		}
		for _, reg := range registries {
			if reg.ID == app.Input.RegistryID {
				item.Registry = reg.Name
			}
		}
		for key := range app.Input.Environment {
			item.Variables = append(item.Variables, key)
		}
		sort.Strings(item.Variables)
		for _, m := range app.Input.Mounts {
			if m.Source != "" {
				item.Volumes = append(item.Volumes, m.Source)
			}
		}
		for _, rt := range app.Routes {
			item.Domains = append(item.Domains, rt.Hostname)
		}
		// By source, never by name: another app may have the same name.
		if a, ok := imported[app.Source]; ok {
			item.ID, item.ProjectID, item.Status = a.ID, a.ProjectID, "exists"
		} else {
			if msg := appProblem(app.Input); msg != "" {
				out.Notes = append(out.Notes, dokploy.Note{App: app.Input.Name, Kind: "skipped", Text: "app not imported: " + msg})
				continue
			}
			if !s.mayChangeApp(w, r, store.AppInput{}, app.Input) {
				return
			}
		}
		out.Apps = append(out.Apps, item)
		apps = append(apps, app)
	}

	if in.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}

	for i, app := range apps {
		if out.Apps[i].Status == "exists" {
			continue
		}
		a, err := s.store.CreateApp(ctx, p.ID, app.Input)
		if s.storeError(w, "create app", err, "an app named "+app.Input.Name+" already exists in the project") {
			return
		}
		if err := s.store.SetAppHealthCheck(ctx, a.ID, store.LegacyHealthCheck()); err != nil {
			s.log.Error("default health check", "app", a.ID, "error", err)
		}
		detail := "dokploy " + app.Kind
		if a.Image != "" {
			detail += " " + a.Image
		} else if a.Git.Repository != "" {
			detail += " " + a.Git.Repository
		}
		s.audit(r, "app.create", "app", a.ID, a.Name, detail)
		out.Apps[i].ID, out.Apps[i].ProjectID, out.Apps[i].Status = a.ID, a.ProjectID, "created"
	}

	if in.Routes {
		for i, app := range apps {
			for _, rt := range app.Routes {
				status, msg := s.dokployRoute(r, out.Apps[i].ID, rt)
				out.Apps[i].Routes = append(out.Apps[i].Routes, dokployRouteJ{Hostname: rt.Hostname, Path: rt.Path, Status: status})
				if msg != "" {
					out.Notes = append(out.Notes, dokploy.Note{App: app.Input.Name, Kind: "skipped", Text: rt.Hostname + rt.Path + ": " + msg})
				}
			}
			for _, rd := range app.Redirects {
				status, msg := s.dokployRedirect(r, rd)
				out.Apps[i].Redirects = append(out.Apps[i].Redirects, dokployRedirectJ{Hostname: rd.Hostname, Target: rd.Target, Status: status})
				if msg != "" {
					out.Notes = append(out.Notes, dokploy.Note{App: app.Input.Name, Kind: "skipped", Text: rd.Hostname + " -> " + rd.Target + ": " + msg})
				}
			}
		}
		if !s.applyProxy(ctx) {
			out.Notes = append(out.Notes, dokploy.Note{Kind: "check", Text: "the routes are saved, but the proxy could not be updated; they apply when it is back"})
		} else if p, ok := s.proxy.(interface{ Unserved() []string }); ok {
			unserved := p.Unserved()
			for i, app := range apps {
				for _, rt := range out.Apps[i].Routes {
					if host, _ := splitAddress(rt.Hostname); rt.Status != "skipped" && slices.Contains(unserved, host) {
						out.Notes = append(out.Notes, dokploy.Note{App: app.Input.Name, Kind: "check", Text: host + ": the route is saved but not served, because something else in the panel uses this hostname"})
					}
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, out)
}

// sendsKeyInClear reports whether rawURL is plain HTTP to an address outside the server's
// own networks. A name that does not resolve is let through; the request then fails.
func (s *Server) sendsKeyInClear(ctx context.Context, rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "http" {
		return false
	}
	for _, a := range s.hostAddrs(ctx, u.Host) {
		if !internalAddr(a) {
			return true
		}
	}
	return false
}

// otherTeamsHost says why host is not this team's to route, "" when it is.
func (s *Server) otherTeamsHost(ctx context.Context, host string) string {
	org, err := s.store.OrgOf(ctx, store.KindHost, host)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && org == store.OrgFrom(ctx):
		return ""
	case err != nil:
		return "could not check who uses this hostname"
	}
	return "another team uses this hostname"
}

func (s *Server) dokployRoute(r *http.Request, appID string, rt dokploy.Route) (status, msg string) {
	ctx := r.Context()
	// As validRoute stores them: the checks below must see the same hostname and path.
	host, _ := splitAddress(rt.Hostname)
	p, ok := store.NormalizePath(rt.Path)
	if !ok {
		return "skipped", "not a path the panel can route"
	}
	// First: what follows names the app or the target the hostname has now.
	if msg := s.otherTeamsHost(ctx, host); msg != "" {
		return "skipped", msg
	}
	routes, err := s.store.HostRoutes(ctx, host)
	if err != nil {
		return "skipped", "could not read its routes"
	}
	for _, existing := range routes {
		if existing.Path == p {
			if existing.AppID == appID {
				return "exists", ""
			}
			return "skipped", "already routed to " + existing.AppName
		}
	}
	in := routeInput{
		Hostname:    host,
		Path:        p,
		AppID:       appID,
		StripPrefix: rt.StripPrefix,
		TLSMode:     rt.TLSMode,
	}
	pw := &problemWriter{header: http.Header{}}
	if !s.validRoute(pw, r, &in, nil) {
		return "skipped", pw.message("not a hostname the panel can route")
	}
	created, err := s.store.CreateRoute(ctx, in.store())
	if err != nil {
		return "skipped", strings.TrimPrefix(err.Error(), "store: ")
	}
	s.audit(r, "route.add", "app", created.AppID, created.AppName, created.Hostname+created.Path)
	return "created", ""
}

func (s *Server) dokployRedirect(r *http.Request, rd dokploy.HostRedirect) (status, msg string) {
	ctx := r.Context()
	host, _ := splitAddress(rd.Hostname)
	target, _ := splitAddress(rd.Target)
	if proxy.ValidHost(host) != nil || proxy.IsWildcard(host) {
		return "skipped", "invalid redirect hostname"
	}
	if proxy.ValidHost(target) != nil || proxy.IsWildcard(target) {
		return "skipped", "invalid redirect target"
	}
	if host == target {
		return "skipped", "hostname cannot redirect to itself"
	}
	if msg := s.otherTeamsHost(ctx, host); msg != "" {
		return "skipped", msg
	}
	if existing, err := s.store.HostRedirect(ctx, host); err == nil {
		if existing.Target == target {
			return "exists", ""
		}
		return "skipped", "already redirects to " + existing.Target
	} else if !errors.Is(err, store.ErrNotFound) {
		return "skipped", "could not check existing redirects"
	}
	pw := &problemWriter{header: http.Header{}}
	if s.hostReserved(pw, r, host) {
		return "skipped", pw.message("this hostname is reserved")
	}
	// A hostname the panel used to answer on still receives its old session cookies.
	if msg, err := s.retiredHostProblem(r, host, false); err != nil {
		return "skipped", "could not check hostname"
	} else if msg != "" {
		return "skipped", msg
	}
	if taken, err := s.store.HostRouted(ctx, host); err != nil {
		return "skipped", "could not check hostname"
	} else if taken {
		return "skipped", "hostname already has routes"
	}
	if _, err := s.store.HostRedirect(ctx, target); err == nil {
		return "skipped", "target is itself a redirect"
	}
	created, err := s.store.CreateRedirect(ctx, host, target, store.TLSAuto)
	if err != nil {
		return "skipped", strings.TrimPrefix(err.Error(), "store: ")
	}
	s.audit(r, "redirect.add", "redirect", created.ID, created.Hostname, created.Target)
	return "created", ""
}
