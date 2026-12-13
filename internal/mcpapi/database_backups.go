package mcpapi

import (
	"app/internal/store"
	"net/http"
)

func (s *Server) handleDatabaseBackups(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	if _, e := s.store.GetDBInstance(r.Context(), r.PathValue("id")); s.storeError(w, "get database", e, "") {
		return
	}
	list, e := s.store.ListDBBackups(r.Context(), r.PathValue("id"))
	if s.storeError(w, "list backups", e, "") {
		return
	}
	writeJSON(w, 200, list)
}

func (s *Server) handleBackupPolicies(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	if _, e := s.store.GetDBInstance(r.Context(), r.PathValue("id")); s.storeError(w, "get database", e, "") {
		return
	}
	if r.Method == "GET" {
		p, e := s.store.BackupPolicies(r.Context(), r.PathValue("id"))
		if s.storeError(w, "list backup policies", e, "") {
			return
		}
		writeJSON(w, 200, p)
		return
	}
	var in struct {
		Database       string `json:"database"`
		S3ConnectionID string `json:"s3_connection_id"`
		Enabled        bool   `json:"enabled"`
		Frequency      string `json:"frequency"`
		Hour           int    `json:"hour"`
		Minute         int    `json:"minute"`
		Weekday        int    `json:"weekday"`
		KeepCount      int    `json:"keep_count"`
		Cron           string `json:"cron"`
		Scope          string `json:"scope"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, e := s.databases.SaveBackupPolicy(r.Context(), store.BackupPolicy{InstanceID: r.PathValue("id"), DatabaseName: in.Database, S3ConnectionID: in.S3ConnectionID, Enabled: in.Enabled, Frequency: in.Frequency, Hour: in.Hour, Minute: in.Minute, Weekday: in.Weekday, KeepCount: in.KeepCount, Cron: in.Cron, Scope: in.Scope})
	if s.databaseError(w, e) {
		return
	}
	target := p.DatabaseName
	if p.Scope == "instance" {
		target = "all databases"
	}
	s.audit(r, "database.backup_policy", "database", p.InstanceID, target, "Updated backup schedule and retention")
	writeJSON(w, 200, p)
}

func (s *Server) handleOrphanBackups(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	list, e := s.store.ListOrphanDBBackups(r.Context())
	if s.storeError(w, "list backups of deleted instances", e, "") {
		return
	}
	writeJSON(w, 200, list)
}
