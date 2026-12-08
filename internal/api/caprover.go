package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"panel/internal/caprover"
	"panel/internal/store"
)

// maxCapRoverConfig bounds the config an import reads: CapRover keeps every version of
// every app in it.
const maxCapRoverConfig = 4 << 20

type capRoverAppJSON struct {
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name"`
	Status    string           `json:"status"` // new (dry run), created, or exists: an app of this name was here already
	Image     string           `json:"image"`
	Registry  string           `json:"registry,omitempty"` // the registry it pulls from with credentials, by name
	Port      int              `json:"port"`
	Web       bool             `json:"web"`
	Service   string           `json:"service"`   // CapRover's swarm service, to stop at cutover
	Variables []string         `json:"variables"` // names only
	Volumes   []string         `json:"volumes"`   // Docker volumes reused
	Ports     []store.AppPort  `json:"ports"`
	Aliases   []string         `json:"aliases"`
	Domains   []string         `json:"domains"`
	Routes    []capRoverRouteJ `json:"routes"` // with routes: what became of each domain
}

type capRoverRouteJ struct {
	Hostname string `json:"hostname"`
	Status   string `json:"status"` // created, exists, or skipped (see the notes)
}

type capRoverResultJSON struct {
	RootDomain string            `json:"root_domain"`
	Apps       []capRoverAppJSON `json:"apps"`
	Notes      []caprover.Note   `json:"notes"`
}

// handleImportCapRover moves the apps of a CapRover server into the project: one app for
// each CapRover app, created stopped, with CapRover's volumes, ports and service names.
// An app whose name the project has already is left as it is, so the import can run again.
// With routes, each app's domains are routed too: do that once CapRover no longer holds
// ports 80 and 443, or the proxy cannot get certificates for them. With dry_run nothing
// is created.
func (s *Server) handleImportCapRover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Config json.RawMessage `json:"config"`
		DryRun bool            `json:"dry_run"`
		Routes bool            `json:"routes"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCapRoverConfig))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the config must be at most 4 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "request body must be valid JSON: {\"config\": <config-captain.json>}")
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "request body must hold a single JSON object")
		return
	}
	ctx := r.Context()
	p, err := s.store.GetProject(ctx, r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	// The config may come as a JSON string too (jq -Rs).
	raw := []byte(in.Config)
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = []byte(text)
	}
	result, err := caprover.Convert(raw)
	if err != nil {
		invalid(w, err.Error())
		return
	}
	existing, err := s.store.ListApps(ctx, p.ID)
	if err != nil {
		s.internal(w, "list apps", err)
		return
	}
	// Each app pulls with the credentials of the registry its image is on, when the
	// panel has one: CapRover's own logins cannot be read from its config.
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
		if reg, ok := registryFor[store.ImageServer(result.Apps[i].Input.Image)]; ok {
			result.Apps[i].Input.RegistryID = reg.ID
		}
	}
	have := map[string]store.App{}
	for _, a := range existing {
		have[a.Name] = a
	}
	out := capRoverResultJSON{RootDomain: result.RootDomain, Apps: []capRoverAppJSON{}, Notes: append([]caprover.Note{}, result.Notes...)}
	for _, app := range result.Apps {
		item := capRoverAppJSON{Name: app.Input.Name, Status: "new", Image: app.Input.Image, Port: app.Input.Port, Web: app.Web,
			Service: app.Service, Variables: []string{}, Volumes: []string{}, Ports: append([]store.AppPort{}, app.Input.Ports...),
			Aliases: app.Input.Aliases, Domains: append([]string{}, app.Domains...), Routes: []capRoverRouteJ{}}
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
			item.Volumes = append(item.Volumes, m.Source)
		}
		if a, ok := have[app.Input.Name]; ok {
			item.ID, item.Status = a.ID, "exists"
		} else {
			if msg := appProblem(app.Input); msg != "" {
				invalid(w, "app "+app.Input.Name+": "+msg)
				return
			}
			if !s.mayChangeApp(w, r, store.AppInput{}, app.Input) {
				return
			}
		}
		out.Apps = append(out.Apps, item)
	}
	if in.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	for i, app := range result.Apps {
		if out.Apps[i].Status == "exists" {
			continue
		}
		a, err := s.store.CreateApp(ctx, p.ID, app.Input)
		if s.storeError(w, "create app", err, "an app named "+app.Input.Name+" already exists in the project") {
			return
		}
		// What CapRover moved is known to run; whether it answers on its port is not.
		if err := s.store.SetAppHealthCheck(ctx, a.ID, store.LegacyHealthCheck()); err != nil {
			s.log.Error("default health check", "app", a.ID, "error", err)
		}
		s.audit(r, "app.create", "app", a.ID, a.Name, "caprover "+a.Image)
		out.Apps[i].ID, out.Apps[i].Status = a.ID, "created"
	}
	if in.Routes {
		for i, app := range result.Apps {
			for _, host := range app.Domains {
				status, msg := s.capRoverRoute(r, out.Apps[i].ID, host)
				out.Apps[i].Routes = append(out.Apps[i].Routes, capRoverRouteJ{Hostname: host, Status: status})
				if msg != "" {
					out.Notes = append(out.Notes, caprover.Note{App: app.Input.Name, Kind: "skipped", Text: host + ": " + msg})
				}
			}
		}
		if !s.applyProxy(ctx) {
			out.Notes = append(out.Notes, caprover.Note{Kind: "check", Text: "the routes are saved, but the proxy could not be updated; they apply when it is back"})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// capRoverRoute routes host to the app, as POST /api/routes would, and says how it went.
func (s *Server) capRoverRoute(r *http.Request, appID, host string) (status, msg string) {
	ctx := r.Context()
	routes, err := s.store.HostRoutes(ctx, host)
	if err != nil {
		return "skipped", "could not read its routes"
	}
	for _, rt := range routes {
		if rt.Path == "/" {
			if rt.AppID == appID {
				return "exists", ""
			}
			return "skipped", "already routed to " + rt.AppName
		}
	}
	if org, err := s.store.OrgOf(ctx, store.KindHost, host); err == nil && org != store.OrgFrom(ctx) {
		return "skipped", "another organisation uses this hostname"
	}
	in := routeInput{Hostname: host, Path: "/", AppID: appID}
	p := &problemWriter{header: http.Header{}}
	if !s.validRoute(p, r, &in, nil) {
		var body errorBody
		if json.Unmarshal([]byte(p.body.String()), &body) == nil && body.Error.Message != "" {
			return "skipped", body.Error.Message
		}
		return "skipped", "not a hostname the panel can route"
	}
	rt, err := s.store.CreateRoute(ctx, in.store())
	if err != nil {
		return "skipped", strings.TrimPrefix(err.Error(), "store: ")
	}
	s.audit(r, "route.add", "app", rt.AppID, rt.AppName, rt.Hostname+rt.Path)
	return "created", ""
}
