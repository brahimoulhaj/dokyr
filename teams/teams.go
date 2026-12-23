// Package teams settles which organisation a signed-in request acts in, and the user's
// role there, the way the panel's API does (account.ActAs).
package teams

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/store"
	"app/models"
	"app/services"
)

// sessionKey holds the organisation the user last switched to.
const sessionKey = "org"

type Team struct {
	ID        string
	Name      string
	Role      models.Role
	Suspended bool
	Orgs      []store.Organization
}

type contextKey struct{}

// FromContext returns the team the request acts in, or nil for a guest.
func FromContext(ctx context.Context) *Team {
	team, _ := ctx.Value(contextKey{}).(*Team)

	return team
}

// Resolve runs on every web route. A guest passes through untouched. A user who belongs
// to no organisation (and is no platform admin) can only log out.
type Resolve struct{}

func (Resolve) Handle(r *web.Request, next web.Next) *web.Response {
	user := auth.User[models.User](r)
	if user == nil {
		return next(r)
	}

	team, err := resolve(r, user)
	if errors.Is(err, store.ErrNotFound) {
		if exempt(r) {
			return next(r)
		}

		return web.Abortf(http.StatusForbidden, "You are not a member of this team.")
	}
	if err != nil {
		return web.Fail(err)
	}

	if res := allowed(r, team); res != nil {
		return res
	}

	ctx := store.WithOrg(context.WithValue(r.Context(), contextKey{}, team), team.ID)

	return next(r.WithContext(ctx))
}

// Switch makes orgID the organisation the user acts in. It fails with
// store.ErrNotFound when they may not act there.
func Switch(r *web.Request, orgID string) error {
	user := auth.User[models.User](r)
	if _, _, err := services.Accounts(r).ActAs(r, panelUser(user), orgID); err != nil {
		return err
	}
	r.Session().Put(sessionKey, orgID)

	return nil
}

func resolve(r *web.Request, user *models.User) (*Team, error) {
	accounts := services.Accounts(r)
	chosen, _ := r.Session().Value[string](sessionKey)

	acting, orgID, err := accounts.ActAs(r, panelUser(user), chosen)
	if chosen != "" && errors.Is(err, store.ErrNotFound) {
		// An organisation they have since left: their first one.
		r.Session().Forget(sessionKey)
		acting, orgID, err = accounts.ActAs(r, panelUser(user), "")
	}
	if err != nil {
		return nil, err
	}

	st := services.Store(r)
	org, err := st.GetOrganization(r, orgID)
	if err != nil {
		return nil, err
	}
	orgs, err := st.UserOrganizations(r, user.ID)
	if err != nil {
		return nil, err
	}

	return &Team{ID: org.ID, Name: org.Name, Role: models.Role(acting.Role), Suspended: acting.Suspended, Orgs: orgs}, nil
}

// allowed applies the panel's two blanket rules (internal/api.allowed): a suspended team
// can only be viewed, and a maintainer cannot delete. Every route gets them, so a route
// added later is covered without anyone remembering to say so.
func allowed(r *web.Request, team *Team) *web.Response {
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead
	if team.Suspended && !safe && !exempt(r) {
		return web.Abortf(http.StatusForbidden, "This team is suspended: it can only be viewed.")
	}
	if r.Method == http.MethodDelete && !selfOwned(r) && team.Role != account.RoleOwner && team.Role != account.RoleAdmin {
		return web.Abortf(http.StatusForbidden, "Your role cannot delete this; ask an admin.")
	}

	return nil
}

// selfOwned routes operate on the signed-in user's own credentials (tokens, grants, passkeys),
// which maintainers may always revoke for themselves.
func selfOwned(r *web.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/tokens/") ||
		strings.HasPrefix(r.URL.Path, "/settings/data/auth/") || strings.HasPrefix(r.URL.Path, "/settings/passkeys/") ||
		strings.HasSuffix(r.URL.Path, "/deploy-hook")
}

// exempt routes stay open to anyone signed in: leaving, moving to another team, or accepting an invite.
func exempt(r *web.Request) bool {
	return r.URL.Path == "/logout" || r.URL.Path == "/org" || r.URL.Path == "/invite"
}

// Actor is the signed-in user with their role in the team the request acts in, as the
// panel's API knows them. Only for requests that passed Resolve with a team.
func Actor(ctx context.Context) store.User {
	user, team := models.CurrentUser(ctx), FromContext(ctx)

	return store.User{ID: user.ID, Email: user.Email, Role: string(team.Role), PlatformAdmin: user.PlatformAdmin, Suspended: team.Suspended}
}

func panelUser(u *models.User) store.User {
	return store.User{ID: u.ID, Email: u.Email, PasswordHash: u.PasswordHash, Role: string(u.Role), PlatformAdmin: u.PlatformAdmin}
}
