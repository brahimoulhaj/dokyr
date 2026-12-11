package cliapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/internal/account"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
)

type tokenContextKey struct{}

// TokenFromContext returns the API token used to authenticate the current request, if any.
func TokenFromContext(ctx context.Context) *store.APIToken {
	tok, _ := ctx.Value(tokenContextKey{}).(*store.APIToken)
	return tok
}

// TokenUser is a Laravel Go request guard for `auth.Via` that authenticates
// `Authorization: Bearer <token>` requests via SHA-256 token lookup.
func TokenUser(r *web.Request) (*models.User, error) {
	raw := strings.TrimSpace(r.BearerToken())
	if raw == "" {
		return nil, nil
	}

	st := services.Store(r)
	tok, u, err := st.APITokenUser(r, panelauth.HashToken(raw))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if err := st.TouchAPIToken(r, tok.ID); err != nil {
		slog.ErrorContext(r, "touch api token", "token_id", tok.ID, "error", err)
	}

	acting, _, err := services.Accounts(r).ActAs(r, u, tok.OrgID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &models.User{
		ID:            u.ID,
		Email:         u.Email,
		PasswordHash:  u.PasswordHash,
		Role:          models.Role(acting.Role),
		PlatformAdmin: u.PlatformAdmin,
	}, nil
}

// Scope attaches the token's organisation (or the user's first org when ActingAs is used
// in tests) to the request context and enforces the panel's blanket API permission rules.
type Scope struct{}

func (Scope) Handle(r *web.Request, next web.Next) *web.Response {
	user := auth.User[models.User](r)
	if user == nil {
		return web.JSON(map[string]string{
			"error":   "unauthorized",
			"message": "sign in to continue",
		}).WithStatus(http.StatusUnauthorized)
	}

	st := services.Store(r)
	var tok *store.APIToken
	orgID := ""
	if raw := strings.TrimSpace(r.BearerToken()); raw != "" {
		if found, _, err := st.APITokenUser(r, panelauth.HashToken(raw)); err == nil {
			tok = &found
			orgID = found.OrgID
		}
	}

	acting, resolvedOrg, err := services.Accounts(r).ActAs(r, store.User{
		ID:            user.ID,
		Email:         user.Email,
		PasswordHash:  user.PasswordHash,
		Role:          string(user.Role),
		PlatformAdmin: user.PlatformAdmin,
	}, orgID)
	if errors.Is(err, store.ErrNotFound) {
		return web.JSON(map[string]string{
			"error":   "not_member",
			"message": "you are not a member of this team",
		}).WithStatus(http.StatusForbidden)
	}
	if err != nil {
		return web.Fail(err)
	}

	safe := r.Method == http.MethodGet || r.Method == http.MethodHead
	if acting.Suspended && !safe {
		return web.JSON(map[string]string{
			"error":   "org_suspended",
			"message": "this team is suspended: it can only be viewed",
		}).WithStatus(http.StatusForbidden)
	}
	if r.Method == http.MethodDelete && acting.Role != account.RoleOwner && acting.Role != account.RoleAdmin && !strings.HasSuffix(r.URL.Path, "/deploy-hook") {
		return web.JSON(map[string]string{
			"error":   "forbidden",
			"message": "your role cannot delete this; ask an admin",
		}).WithStatus(http.StatusForbidden)
	}

	ctx := store.WithOrg(r.Context(), resolvedOrg)
	if tok != nil {
		ctx = context.WithValue(ctx, tokenContextKey{}, tok)
	}

	return next(r.WithContext(ctx))
}
