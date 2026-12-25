package api

import (
	"context"
	"net/http"

	"panel/internal/account"
	"panel/internal/store"
)

func vpcMismatch(w http.ResponseWriter) { invalid(w, "Choose the same VPC for the app and database") }

func validVPC(w http.ResponseWriter, vpc *string) bool {
	if store.ValidVPC(vpc) {
		return true
	}
	invalid(w, "Use a VPC name of up to 48 lowercase letters, digits or hyphens, starting with a letter")
	return false
}

func (s *Server) handleVPCs(w http.ResponseWriter, r *http.Request) {
	names, err := s.store.VPCs(r.Context())
	if s.storeError(w, "list VPCs", err, "") {
		return
	}
	writeJSON(w, 200, names)
}

func (s *Server) handleAppVPC(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VPC    *string `json:"vpc"`
		Cancel bool    `json:"cancel"`
	}
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) {
		return
	}
	if (in.VPC == nil) != in.Cancel {
		invalid(w, "Choose a VPC or cancel the pending change")
		return
	}
	if !s.migrating.TryLock() {
		writeError(w, 409, "migration_busy", "Another network migration is in progress")
		return
	}
	defer s.migrating.Unlock()
	ctx := r.Context()
	a, err := s.store.GetApp(ctx, r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if err = s.store.StageAppVPC(ctx, a, in.VPC); s.storeError(w, "save VPC", err, "Wait for pending deployments to finish") {
		return
	}
	s.audit(r, "app.vpc", "app", a.ID, a.Name, "")
	s.handleGetApp(w, r)
}

func (s *Server) handleDBPlacement(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		VPC   *string `json:"vpc"`
		Swarm *bool   `json:"swarm_service"`
	}
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) {
		return
	}
	if in.Swarm == nil && in.VPC == nil {
		invalid(w, "Choose a VPC or runtime")
		return
	}
	if in.Swarm != nil {
		if !userFrom(r.Context()).PlatformAdmin || userFrom(r.Context()).Role != account.RoleOwner {
			writeError(w, 403, "forbidden", "only the server's owner can do this")
			return
		}
		if s.manager() == nil {
			writeError(w, 409, "swarm_disabled", "Swarm is disabled")
			return
		}
	}
	if !s.migrating.TryLock() {
		writeError(w, 409, "migration_busy", "Another network migration is in progress")
		return
	}
	defer s.migrating.Unlock()
	d, err := s.databases.ConfigureStopped(r.Context(), r.PathValue("id"), in.VPC, in.Swarm)
	if s.databaseError(w, err) {
		return
	}
	s.audit(r, "database.placement", "database", d.ID, d.Name, "")
	writeJSON(w, 200, s.databaseJSON(r.Context(), d))
}

// handleDatabaseSharing opens a database to the apps of every project of the team, or closes
// it. Only for admins: it widens who can reach the data of a database, past the network a
// project chose for it.
func (s *Server) handleDatabaseSharing(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		Shared *bool `json:"shared"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Shared == nil {
		invalid(w, "Choose whether the database is accessible from all projects")
		return
	}
	if !s.migrating.TryLock() {
		writeError(w, 409, "migration_busy", "Another network migration is in progress")
		return
	}
	defer s.migrating.Unlock()
	d, err := s.databases.SetShared(r.Context(), r.PathValue("id"), *in.Shared)
	if s.databaseError(w, err) {
		return
	}
	// The change is made even when the client has gone: so is its record.
	r = r.WithContext(context.WithoutCancel(r.Context()))
	action := "database.unshare"
	if d.Shared {
		action = "database.share"
	}
	s.audit(r, action, "database", d.ID, d.Name, "")
	writeJSON(w, 200, s.databaseJSON(r.Context(), d))
}
