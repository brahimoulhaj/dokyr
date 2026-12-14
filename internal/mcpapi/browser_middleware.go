package mcpapi

import (
	"net/http"

	"app/internal/account"
)

// ownerOnly is for managing users and their roles.
func ownerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != account.RoleOwner {
			writeError(w, http.StatusForbidden, "forbidden", "only the owner can manage users")
			return
		}
		next(w, r)
	}
}
