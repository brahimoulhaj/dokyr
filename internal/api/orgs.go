package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"panel/internal/store"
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

var slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)

// slugFor makes a slug from a name: lower case letters, digits and single hyphens.
func slugFor(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// handleCreateOrg creates an organisation with the caller as its owner. Platform admins
// only for now: customers will get theirs at sign-up.
func (s *Server) handleCreateOrg(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Slug == "" {
		in.Slug = slugFor(in.Name)
	}
	if in.Name == "" || len(in.Name) > 80 {
		writeError(w, http.StatusUnprocessableEntity, "invalid", "the name must have 1 to 80 characters")
		return
	}
	if !slugPattern.MatchString(in.Slug) {
		writeError(w, http.StatusUnprocessableEntity, "invalid", "the slug must be 1 to 40 lower case letters, digits and hyphens")
		return
	}
	u := userFrom(r.Context())
	o, err := s.store.CreateOrganization(r.Context(), in.Name, in.Slug, u.ID)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "conflict", "an organisation already uses this slug")
		return
	}
	if err != nil {
		s.internal(w, "create organisation", err)
		return
	}
	o.Role = "owner"
	s.audit(r, "org.create", "org", o.ID, o.Name, "")
	writeJSON(w, http.StatusCreated, toOrgJSON(o))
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
		writeError(w, http.StatusConflict, "conflict", "the default organisation cannot be suspended")
		return
	}
	if err := s.store.SetOrganizationStatus(r.Context(), id, in.Status); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "no such organisation")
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
