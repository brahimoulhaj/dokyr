package api

import (
	"net/http"
	"panel/internal/store"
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
func (s *Server) handleDatabaseBackupAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireDatabases(w) {
			return
		}
		var in struct {
			Database       string `json:"database"`
			S3ConnectionID string `json:"s3_connection_id"`
			BackupID       string `json:"backup_id"`
			Name           string `json:"name"`
			Scope          string `json:"scope"` // "instance" backs up every database
		}
		if !readJSON(w, r, &in) {
			return
		}
		op, e := s.databases.BackupAction(r.Context(), r.PathValue("id"), action, map[string]string{"database": in.Database, "s3_connection_id": in.S3ConnectionID, "backup_id": in.BackupID, "name": in.Name, "scope": in.Scope})
		if s.databaseError(w, e) {
			return
		}
		s.audit(r, "database."+action, "database", op.InstanceID, op.InstanceName, op.Detail)
		writeJSON(w, 202, map[string]any{"operation": op})
	}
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

func (s *Server) handleDeleteDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	d, e := s.store.GetDBInstance(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get database", e, "") {
		return
	}
	b, e := s.databases.DeleteBackup(r.Context(), d.ID, r.PathValue("backup"))
	if s.databaseError(w, e) {
		return
	}
	s.audit(r, "database.backup_delete", "database", d.ID, d.Name, "Deleted backup of "+b.DatabaseName+" ("+b.ID+")")
	w.WriteHeader(http.StatusNoContent)
}

// handleRestoreInstance creates a new instance from a whole-instance backup of
// this one. Engine, version and initial names come from the backup's manifest.
func (s *Server) handleRestoreInstance(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		BackupID  string  `json:"backup_id"`
		WorkerID  string  `json:"worker_id"`
		VPC       *string `json:"vpc"`
		ProjectID string  `json:"project_id"`
		Name      string  `json:"name"`
		CPULimit  float64 `json:"cpu_limit"`
		MemoryMB  int64   `json:"memory_mb"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !validVPC(w, in.VPC) {
		return
	}
	source := r.PathValue("id")
	if in.ProjectID == "" {
		if d, e := s.store.GetDBInstance(r.Context(), source); e == nil {
			in.ProjectID, in.CPULimit, in.MemoryMB = d.ProjectID, d.CPULimit, d.MemoryMB
		}
	}
	if !s.validDatabaseTarget(w, r, in.WorkerID) || !s.placeIn(w, r, in.ProjectID, &in.VPC) {
		return
	}
	d, op, e := s.databases.RestoreInstance(r.Context(), source, in.BackupID, store.DBInstance{VPC: in.VPC, WorkerID: in.WorkerID, ProjectID: in.ProjectID, Name: in.Name, CPULimit: in.CPULimit, MemoryMB: in.MemoryMB})
	if s.databaseError(w, e) {
		return
	}
	s.audit(r, "database.restore_instance", "database", d.ID, d.Name, "Restored from backup "+in.BackupID+" of "+source)
	out := s.databaseJSON(r.Context(), d)
	out.Operation = &op
	writeJSON(w, 202, out)
}

// Backups of deleted instances stay in S3 and in the panel's records; these
// handlers list them, restore them elsewhere and delete them.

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

func (s *Server) handleDeleteOrphanBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	o, e := s.databases.DeleteOrphanBackup(r.Context(), r.PathValue("backup"))
	if s.databaseError(w, e) {
		return
	}
	target := o.DatabaseName
	if o.Scope == "instance" {
		target = "all databases"
	}
	s.audit(r, "database.backup_delete", "database", o.InstanceID, o.InstanceName, "Deleted backup of "+target+" ("+o.ID+") of a deleted instance")
	w.WriteHeader(http.StatusNoContent)
}

// handleRestoreOrphanBackup restores a whole-instance backup into a new instance,
// or a single-database backup into a new database on an existing instance.
func (s *Server) handleRestoreOrphanBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		VPC       *string `json:"vpc"`
		ProjectID string  `json:"project_id"`
		Name      string  `json:"name"`
		CPULimit  float64 `json:"cpu_limit"`
		MemoryMB  int64   `json:"memory_mb"`
		TargetID  string  `json:"target_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	o, e := s.store.GetOrphanDBBackup(r.Context(), r.PathValue("backup"))
	if s.storeError(w, "get backup", e, "") {
		return
	}
	if o.Scope == "instance" {
		if !validVPC(w, in.VPC) {
			return
		}
		if in.ProjectID == "" {
			in.ProjectID = o.ProjectID
		}
		if !s.placeIn(w, r, in.ProjectID, &in.VPC) {
			return
		}
		d, op, e := s.databases.RestoreInstance(r.Context(), o.InstanceID, o.ID, store.DBInstance{VPC: in.VPC, ProjectID: in.ProjectID, Name: in.Name, CPULimit: in.CPULimit, MemoryMB: in.MemoryMB})
		if s.databaseError(w, e) {
			return
		}
		s.audit(r, "database.restore_instance", "database", d.ID, d.Name, "Restored from backup "+o.ID+" of deleted instance "+o.InstanceName)
		out := s.databaseJSON(r.Context(), d)
		out.Operation = &op
		writeJSON(w, 202, out)
		return
	}
	op, e := s.databases.BackupAction(r.Context(), in.TargetID, "restore", map[string]string{"backup_id": o.ID, "name": in.Name, "source_id": o.InstanceID})
	if s.databaseError(w, e) {
		return
	}
	s.audit(r, "database.restore", "database", op.InstanceID, op.InstanceName, op.Detail+" (backup of deleted instance "+o.InstanceName+")")
	writeJSON(w, 202, map[string]any{"operation": op})
}
