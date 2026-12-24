package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"panel/internal/database"
	"panel/internal/dokploy"
	"panel/internal/store"
)

// dokployCopyJSON is how a Dokploy PostgreSQL would become a managed database: the values
// to start from, and the copies already made of it.
type dokployCopyJSON struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`  // the source's major version; "" when its image does not say
	Versions     []string          `json:"versions"` // what it can be copied into
	DatabaseName string            `json:"database_name"`
	Username     string            `json:"username"`
	Copies       []dokployCopyDone `json:"copies"`
}

type dokployCopyDone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // of the copy: queued, running, succeeded or failed
}

// copySourceKey is the setting that says how a managed database was copied from another
// platform: the ID of the copy's operation, a space, and the service it was copied from.
func copySourceKey(databaseID string) string { return "database.copied_from." + databaseID }

// copiedDatabases lists the project's managed databases, and by their source those that
// are copies.
func (s *Server) copiedDatabases(ctx context.Context, projectID string) ([]store.DBInstance, map[string][]dokployCopyDone, error) {
	list, err := s.store.ListProjectDBInstances(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	copied := map[string][]dokployCopyDone{}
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
		copied[source] = append(copied[source], dokployCopyDone{ID: d.ID, Name: d.Name, Status: op.Status})
	}
	return list, copied, nil
}

// dokployCopy says how app would be copied, nil when it cannot be.
func (s *Server) dokployCopy(app dokploy.App, existing []store.DBInstance, copied map[string][]dokployCopyDone) *dokployCopyJSON {
	if s.databases == nil || app.Kind != "postgres" || app.Database == nil {
		return nil
	}
	major, ok := dokploy.PostgresMajor(app.Input.Image)
	if !ok {
		return nil
	}
	out := &dokployCopyJSON{Versions: []string{}, Copies: append([]dokployCopyDone{}, copied[app.Source]...)}
	if major > 0 {
		out.Version = strconv.Itoa(major)
	}
	for _, e := range database.Engines() {
		for _, v := range e.Versions {
			if n, err := strconv.Atoi(v); e.ID == "postgres" && err == nil && n >= major {
				out.Versions = append(out.Versions, v)
			}
		}
	}
	if len(out.Versions) == 0 {
		return nil
	}
	name, databaseName, username := database.SuggestInstance(app.Input.Name, app.Database.DatabaseName, app.Database.DatabaseUser)
	taken := func(n string) bool {
		return slices.ContainsFunc(existing, func(d store.DBInstance) bool { return strings.EqualFold(d.Name, n) })
	}
	out.Name, out.DatabaseName, out.Username = name, databaseName, username
	for i := 2; taken(out.Name); i++ {
		out.Name = fmt.Sprintf("%s-%d", name[:min(len(name), 44)], i)
	}
	return out
}

// handleCopyDokployDatabase creates a managed PostgreSQL instance and fills it from one of
// Dokploy's on this server. Dokploy's own is only read, and keeps running.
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
		Source       string  `json:"source"`
		Name         string  `json:"name"`
		Version      string  `json:"version"` // "" for the oldest one that fits
		DatabaseName string  `json:"database_name"`
		Username     string  `json:"username"`
		CPULimit     float64 `json:"cpu_limit"`
		MemoryMB     int64   `json:"memory_mb"`
	}
	if !readDokployJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	p, err := s.store.GetProject(ctx, r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	if !strings.HasPrefix(in.Source, "dokploy:postgres:") {
		invalid(w, "only a PostgreSQL database can be copied into a managed one")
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
	if _, ok := dokploy.PostgresMajor(result.Apps[0].Input.Image); !ok {
		invalid(w, "this database runs an image of its own, not the official postgres one; import it as an app")
		return
	}
	// The network the imported apps of the project are on.
	d, op, notes, err := s.databases.CopyPostgres(ctx, database.CopySource{
		Service: from.AppName, Database: from.DatabaseName, Username: from.DatabaseUser, Password: from.DatabasePassword,
	}, store.DBInstance{
		ProjectID: p.ID, Name: in.Name, Version: in.Version, DatabaseName: in.DatabaseName, Username: in.Username, CPULimit: in.CPULimit, MemoryMB: in.MemoryMB,
	})
	if s.databaseError(w, err) {
		return
	}
	if err := s.store.SetSetting(ctx, copySourceKey(d.ID), op.ID+" "+in.Source); err != nil {
		s.log.Error("record a copied database's source", "database", d.ID, "error", err)
	}
	s.audit(r, "database.create", "database", d.ID, d.Name, d.Engine+":"+d.Version+" copied from Dokploy "+from.AppName)
	out := struct {
		databaseJSON
		Notes []string `json:"notes"`
	}{s.databaseJSON(ctx, d), append([]string{}, notes...)}
	out.Operation = &op
	writeJSON(w, http.StatusAccepted, out)
}
