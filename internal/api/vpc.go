package api

import (
	"net/http"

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
