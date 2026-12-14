package mcpapi

import (
	"errors"
	"net/http"

	"app/internal/store"
)

// handleSetOrgStatus suspends an organisation (its members can only look) or reactivates it.
func (s *Server) handleSetOrgStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Status != store.OrgActive && in.Status != store.OrgSuspended {
		writeError(w, http.StatusUnprocessableEntity, "invalid", "the status must be active or suspended")
		return
	}
	id := r.PathValue("id")
	if id == store.DefaultOrgID && in.Status == store.OrgSuspended {
		writeError(w, http.StatusConflict, "conflict", "the default team cannot be suspended")
		return
	}
	if err := s.store.SetOrganizationStatus(r.Context(), id, in.Status); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "no such team")
			return
		}
		s.internal(w, "organisation status", err)
		return
	}
	o, err := s.store.GetOrganization(r.Context(), id)
	if err != nil {
		s.internal(w, "get organisation", err)
		return
	}
	s.audit(r, "org."+in.Status, "org", o.ID, o.Name, "")
	writeJSON(w, http.StatusOK, toOrgJSON(o))
}
