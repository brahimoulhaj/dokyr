package api

import (
	"context"
	"net/http"

	"panel/internal/account"
	"panel/internal/store"
)

func vpcMismatch(w http.ResponseWriter) {
	invalid(w, "The app and the database must be on the same network")
}

func validVPC(w http.ResponseWriter, vpc *string) bool {
	if store.ValidVPC(vpc) || *vpc == store.ProjectVPC {
		return true
	}
	invalid(w, "Use a network name of up to 48 lowercase letters, digits or hyphens, starting with a letter")
	return false
}

func noOwnNetwork(w http.ResponseWriter) {
	invalid(w, "This project has no private network: choose Isolated or a named network")
}

// sharedNetwork answers store.ErrSharedNetwork, for a move of an app or a database.
func sharedNetwork(w http.ResponseWriter) {
	writeError(w, http.StatusConflict, "shared_network", "that project is still on the server's shared network, which the apps of every team can reach; give it a private network, or first put what you move on Isolated or a named network (an app changes network when it is deployed)")
}

// placeIn turns the network asked for a new workload into the one to store. Asking for the
// project's by its name is refused where the project has none of its own, as the workload
// would join the server's shared network. Leaving the field out keeps meaning whichever of
// the two the project has.
func (s *Server) placeIn(w http.ResponseWriter, r *http.Request, project string, vpc **string) bool {
	if !s.mayJoin(w, r, *vpc) {
		return false
	}
	if *vpc == nil || **vpc != store.ProjectVPC {
		return true
	}
	p, err := s.store.GetProject(r.Context(), project)
	if s.storeError(w, "get project", err, "") {
		return false
	}
	if !p.OwnNetwork() {
		noOwnNetwork(w)
		return false
	}
	*vpc = nil
	return true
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
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) || !s.mayJoin(w, r, in.VPC) {
		return
	}
	if (in.VPC == nil) != in.Cancel {
		invalid(w, "Choose a network or cancel the pending change")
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
	if in.VPC != nil && *in.VPC == store.ProjectVPC {
		p, err := s.store.GetProject(ctx, a.ProjectID)
		if s.storeError(w, "get project", err, "") {
			return
		}
		if !p.OwnNetwork() {
			noOwnNetwork(w)
			return
		}
	}
	if err = s.store.StageAppVPC(ctx, a, in.VPC); s.storeError(w, "save network", err, "Wait for pending deployments to finish") {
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
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) || !s.mayJoin(w, r, in.VPC) {
		return
	}
	if in.Swarm == nil && in.VPC == nil {
		invalid(w, "Choose a network or runtime")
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
