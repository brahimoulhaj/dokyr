package mcpapi

import (
	"net/http"
)

func (s *Server) handleDatabaseCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	catalog, err := s.databases.Catalog(r.Context(), r.PathValue("id"))
	if s.databaseError(w, err) {
		return
	}
	writeJSON(w, 200, catalog)
}
