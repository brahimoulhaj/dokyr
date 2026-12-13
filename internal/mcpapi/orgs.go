package mcpapi

import (
	"app/internal/store"
	"net/http"
	"time"
)

type orgJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Status    string    `json:"status"`
	Role      string    `json:"role,omitempty"` // the caller's
	CreatedAt time.Time `json:"created_at"`
}

func toOrgJSON(o store.Organization) orgJSON {
	return orgJSON{ID: o.ID, Name: o.Name, Slug: o.Slug, Status: o.Status, Role: o.Role, CreatedAt: o.CreatedAt}
}

// meJSON is who is signed in, where the request acted, and where else they may act.
type meJSON struct {
	userJSON
	PlatformAdmin bool      `json:"platform_admin"`
	Org           orgJSON   `json:"org"`
	Orgs          []orgJSON `json:"orgs"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	org, err := s.store.GetOrganization(ctx, store.OrgFrom(ctx))
	if err != nil {
		s.internal(w, "current organisation", err)
		return
	}
	org.Role = u.Role
	orgs, err := s.store.UserOrganizations(ctx, u.ID)
	if err != nil {
		s.internal(w, "user organisations", err)
		return
	}
	out := meJSON{userJSON: toUserJSON(u), PlatformAdmin: u.PlatformAdmin, Org: toOrgJSON(org), Orgs: []orgJSON{}}
	for _, o := range orgs {
		out.Orgs = append(out.Orgs, toOrgJSON(o))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListOrgs lists the organisations the caller belongs to.
func (s *Server) handleListOrgs(w http.ResponseWriter, r *http.Request) {
	orgs, err := s.store.UserOrganizations(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.internal(w, "user organisations", err)
		return
	}
	writeJSON(w, http.StatusOK, orgsJSON(orgs))
}

func orgsJSON(orgs []store.Organization) []orgJSON {
	out := make([]orgJSON, 0, len(orgs))
	for _, o := range orgs {
		out = append(out, toOrgJSON(o))
	}
	return out
}

// handlePlatformOrgs lists every organisation: for platform admins.
func (s *Server) handlePlatformOrgs(w http.ResponseWriter, r *http.Request) {
	orgs, err := s.store.ListOrganizations(r.Context())
	if err != nil {
		s.internal(w, "list organisations", err)
		return
	}
	writeJSON(w, http.StatusOK, orgsJSON(orgs))
}

// platformOnly is for platform admins, on any panel: what spans organisations.
func platformOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !userFrom(r.Context()).PlatformAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "only a platform admin can do this")
			return
		}
		next(w, r)
	}
}
