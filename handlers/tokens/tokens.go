package tokens

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/internal/brand"
	"app/internal/mcpapi"
	"app/internal/store"
	"app/models"
	"app/services"
)

const createdTokenSessionKey = "created_api_token"

const nameMessage = "name is required, at most 64 characters"

type StoreInput struct {
	Name string `json:"name"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required.Message(nameMessage), rule.Max(64).Message(nameMessage)),
	)
}

// sessionOnly refuses requests carrying an Authorization header so an API token
// can never inspect, mint, or revoke API tokens.
func sessionOnly(r *web.Request) *web.Response {
	if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
		return web.Abortf(http.StatusForbidden, "API tokens can only be managed from a browser session.")
	}
	return nil
}

func Index(r *web.Request) *web.Response {
	if res := sessionOnly(r); res != nil {
		return res
	}

	user := models.CurrentUser(r)
	st := services.Store(r)

	rawTokens, err := st.ListAPITokens(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	items := make([]inertia.Props, len(rawTokens))
	for i, t := range rawTokens {
		items[i] = inertia.Props{
			"id":           t.ID,
			"name":         t.Name,
			"last_used_at": t.LastUsedAt,
			"created_at":   t.CreatedAt,
		}
	}

	rawGrants, err := st.ListOAuthGrants(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	grants := make([]inertia.Props, len(rawGrants))
	for i, g := range rawGrants {
		grants[i] = inertia.Props{
			"id":           g.ID,
			"client_name":  g.ClientName,
			"scope":        g.Scope,
			"last_used_at": g.LastUsedAt,
			"created_at":   g.CreatedAt,
		}
	}

	createdToken, _ := r.Session().Pull[string](createdTokenSessionKey)

	return inertia.Render("Tokens", inertia.Props{
		"tokens":        items,
		"mcp":           mcpapi.ConnectionInfo(st, services.From(r).MCPPublicURL, r.Request),
		"grants":        grants,
		"created_token": createdToken,
	})
}

func Store(r *web.Request) *web.Response {
	if res := sessionOnly(r); res != nil {
		return res
	}

	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	name := strings.TrimSpace(form.Name)
	if name == "" {
		return web.Invalid("name", nameMessage)
	}

	user := models.CurrentUser(r)
	st := services.Store(r)
	secret := brand.Slug + "_" + auth.NewToken()
	tok, err := st.CreateAPIToken(r, user.ID, name, auth.HashToken(secret))
	if err != nil {
		return web.Fail(err)
	}

	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "token.create",
		TargetType: "token",
		TargetID:   tok.ID,
		TargetName: tok.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "token.create", "error", err)
	}

	r.Session().Put(createdTokenSessionKey, secret)
	return web.RedirectRoute("tokens.index")
}

func Destroy(r *web.Request) *web.Response {
	if res := sessionOnly(r); res != nil {
		return res
	}

	user := models.CurrentUser(r)
	st := services.Store(r)
	tok, err := st.DeleteAPIToken(r, user.ID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "token.revoke",
		TargetType: "token",
		TargetID:   tok.ID,
		TargetName: tok.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "token.revoke", "error", err)
	}

	return web.RedirectRoute("tokens.index")
}

func DestroyGrant(r *web.Request) *web.Response {
	if res := sessionOnly(r); res != nil {
		return res
	}

	user := models.CurrentUser(r)
	st := services.Store(r)
	grant, err := st.DeleteOAuthGrant(r, user.ID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "oauth.revoke",
		TargetType: "oauth_grant",
		TargetID:   grant.ID,
		TargetName: grant.ClientName,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "oauth.revoke", "error", err)
	}

	return web.RedirectRoute("tokens.index")
}
