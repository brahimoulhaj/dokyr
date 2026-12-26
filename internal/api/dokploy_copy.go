package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"panel/internal/database"
	"panel/internal/dokploy"
	"panel/internal/store"
)

// databaseCopyJSON is how a database outside the managed ones would become one of them, and
// the copies already made of it.
type databaseCopyJSON struct {
	*database.CopyOffer
	Copies []databaseCopyDone `json:"copies"`
}

type databaseCopyDone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // of the copy: queued, running, succeeded or failed
}

// copySourceKey is the setting that says how a managed database was copied from another
// platform: the ID of the copy's operation, a space, and the service it was copied from.
func copySourceKey(databaseID string) string { return "database.copied_from." + databaseID }

// copiedDatabases lists the organisation's managed databases, and by their source those
// that are copies.
func (s *Server) copiedDatabases(ctx context.Context) ([]store.DBInstance, map[string][]databaseCopyDone, error) {
	list, err := s.store.ListDBInstances(ctx)
	if err != nil {
		return nil, nil, err
	}
	copied := map[string][]databaseCopyDone{}
	for _, d := range list {
		value, ok, err := s.store.GetSetting(ctx, copySourceKey(d.ID))
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		operation, source, _ := strings.Cut(value, " ")
		// Not the instance's own status: it runs before its data has loaded, and may be
		// started again after a copy that failed.
		op, err := s.store.GetDBOperation(ctx, operation)
		if err != nil {
			return nil, nil, err
		}
		copied[source] = append(copied[source], databaseCopyDone{ID: d.ID, Name: d.Name, Status: op.Status})
	}
	return list, copied, nil
}

// databaseCopy says how a database running image would be copied into projectID, nil when
// it cannot be.
func (s *Server) databaseCopy(image, name, databaseName, username, projectID, source string, existing []store.DBInstance, copied map[string][]databaseCopyDone) *databaseCopyJSON {
	if s.databases == nil {
		return nil
	}
	offer := database.Offer(image, name, databaseName, username, func(n string) bool {
		return slices.ContainsFunc(existing, func(d store.DBInstance) bool {
			return d.ProjectID == projectID && strings.EqualFold(d.Name, n)
		})
	})
	if offer == nil {
		return nil
	}
	return &databaseCopyJSON{CopyOffer: offer, Copies: append([]databaseCopyDone{}, copied[source]...)}
}

// copiableKind tells which of Dokploy's kinds of service a managed database can be made of.
func copiableKind(kind string) bool {
	return slices.Contains([]string{"postgres", "mysql", "mariadb", "redis"}, kind)
}

// databaseCopyInput is the instance a copy goes into.
type databaseCopyInput struct {
	Name         string  `json:"name"`
	Version      string  `json:"version"` // "" for the oldest one that fits
	DatabaseName string  `json:"database_name"`
	Username     string  `json:"username"`
	CPULimit     float64 `json:"cpu_limit"`
	MemoryMB     int64   `json:"memory_mb"`
}

func (in databaseCopyInput) instance(projectID, engine string) store.DBInstance {
	return store.DBInstance{ProjectID: projectID, Engine: engine, Name: in.Name, Version: in.Version, DatabaseName: in.DatabaseName, Username: in.Username, CPULimit: in.CPULimit, MemoryMB: in.MemoryMB}
}

// startDatabaseCopy starts the copy, remembers its source and answers the request.
func (s *Server) startDatabaseCopy(w http.ResponseWriter, r *http.Request, from database.CopySource, in store.DBInstance, source, label string) {
	ctx := r.Context()
	d, op, notes, err := s.databases.Copy(ctx, from, in)
	if s.databaseError(w, err) {
		return
	}
	if err := s.store.SetSetting(ctx, copySourceKey(d.ID), op.ID+" "+source); err != nil {
		s.log.Error("record a copied database's source", "database", d.ID, "error", err)
	}
	s.audit(r, "database.create", "database", d.ID, d.Name, d.Engine+":"+d.Version+" copied from "+label)
	out := struct {
		databaseJSON
		Notes []string `json:"notes"`
	}{s.databaseJSON(ctx, d), append([]string{}, notes...)}
	out.Operation = &op
	writeJSON(w, http.StatusAccepted, out)
}

// handleAppDatabaseCopy says how the database an app runs would become a managed one, and
// with POST starts that copy, in the app's project and on its network. The app is only
// read: it keeps running until its owner stops or deletes it.
func (s *Server) handleAppDatabaseCopy(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	ctx := r.Context()
	a, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	image, ok := database.ReadImage(a.Image)
	if !ok || a.SourceType != store.SourceImage {
		invalid(w, "this app does not run the official PostgreSQL, pgvector, MySQL, MariaDB or Redis image")
		return
	}
	var in databaseCopyInput
	if r.Method == http.MethodPost && !readJSON(w, r, &in) {
		return
	}
	from, err := s.databases.AppSource(ctx, a.ID, image.Engine)
	if s.databaseError(w, err) {
		return
	}
	source := "app:" + a.ID
	if r.Method == http.MethodPost {
		instance := in.instance(a.ProjectID, image.Engine)
		instance.VPC = a.VPC
		s.startDatabaseCopy(w, r, from, instance, source, "app "+a.Name)
		return
	}
	existing, copied, err := s.copiedDatabases(ctx)
	if err != nil {
		s.internal(w, "list copied databases", err)
		return
	}
	offer := s.databaseCopy(a.Image, a.Name, from.Database, cmp.Or(from.AppUser, from.Username), a.ProjectID, source, existing, copied)
	if offer == nil {
		invalid(w, "no managed version is as new as this app's; it cannot be copied")
		return
	}
	writeJSON(w, http.StatusOK, offer)
}

// handleCopyDokployDatabase creates a managed instance and fills it from a PostgreSQL,
// MySQL, MariaDB or Redis of Dokploy's on this server. Dokploy's own is only read, and keeps running.
func (s *Server) handleCopyDokployDatabase(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	// It reads a container of the server that no team owns.
	if u := userFrom(r.Context()); !isAdmin(u) || s.multiTenant && !u.PlatformAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only an admin can copy a database from another platform")
		return
	}
	var in struct {
		dokploySource
		databaseCopyInput
		Source string `json:"source"`
	}
	if !readDokployJSON(w, r, &in) {
		return
	}
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	if kind, _, _ := strings.Cut(strings.TrimPrefix(in.Source, "dokploy:"), ":"); !strings.HasPrefix(in.Source, "dokploy:") || !copiableKind(kind) {
		invalid(w, "only a PostgreSQL, MySQL, MariaDB or Redis database can be copied into a managed one")
		return
	}
	snap, ok := s.dokploySnapshot(w, r, in.dokploySource, nil, []string{in.Source})
	if !ok {
		return
	}
	result, err := dokploy.Convert(snap, nil, dokploy.Existing{})
	if err != nil || len(result.Apps) != 1 || result.Apps[0].Database == nil {
		invalid(w, "this database is no longer in Dokploy")
		return
	}
	from := result.Apps[0].Database
	image, ok := database.ReadImage(result.Apps[0].Input.Image)
	if !ok || image.Engine != result.Apps[0].Kind {
		invalid(w, "this database runs an image of its own, not an official one; import it as an app")
		return
	}
	source := database.CopySource{Service: from.AppName, Database: from.DatabaseName, Username: from.DatabaseUser, Password: from.DatabasePassword}
	if (image.Engine == "mysql" || image.Engine == "mariadb") && from.DatabaseRootPassword != "" {
		source.Username, source.Password = "root", from.DatabaseRootPassword // who sees every routine
	}
	// The network the imported apps of the project are on.
	s.startDatabaseCopy(w, r, source, in.instance(p.ID, image.Engine), in.Source, "Dokploy "+from.AppName)
}
