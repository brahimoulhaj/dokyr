package api

import "net/http"

// handleProjectFavorite marks a project as the caller's favorite (PUT) or not (DELETE).
// It changes nothing for anyone else, so any role may do it.
func (s *Server) handleProjectFavorite(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	if err := s.store.SetProjectFavorite(r.Context(), userFrom(r.Context()).ID, p.ID, r.Method == http.MethodPut); err != nil {
		s.internal(w, "set favorite project", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
