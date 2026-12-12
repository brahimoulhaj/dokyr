package gitsources

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/events"
	"app/internal/gitsource"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type StoreInput struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Secret  string `json:"secret"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(64)),
		rule.Field(&f.Type, rule.Required, rule.In(store.GitTypeGitLab, store.GitTypeDeployKey)),
	)
}

func Index(r *web.Request) *web.Response {
	raw, err := services.Store(r).ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	connections := make([]inertia.Props, len(raw))
	for i, c := range raw {
		connections[i] = inertia.Props{
			"id":         c.ID,
			"type":       c.Type,
			"name":       c.Name,
			"base_url":   c.BaseURL,
			"created_at": c.CreatedAt,
		}
		if git := services.From(r).GitSources; git != nil && (c.Type == store.GitTypeGitHubApp || c.Type == store.GitTypeDeployKey) {
			if info, err := git.Get(r, c.ID); err == nil {
				connections[i]["install_url"] = info.InstallURL
				connections[i]["app_url"] = info.AppURL
				connections[i]["public_key"] = info.PublicKey
			}
		}
	}

	projects, err := services.Store(r).ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	choices := make([]inertia.Props, len(projects))
	for i, project := range projects {
		choices[i] = inertia.Props{"id": project.ID, "name": project.Name}
	}
	return inertia.Render("Git", inertia.Props{
		"projects":    choices,
		"connections": connections,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	git := services.From(r).GitSources
	if git == nil {
		return web.Invalid("name", unavailableMessage)
	}
	var conn gitsource.Connection
	if form.Type == store.GitTypeDeployKey {
		conn, err = git.AddDeployKey(r, form.Name)
	} else {
		if teams.FromContext(r).Role == models.Maintainer && form.BaseURL != "" {
			u, parseErr := url.Parse(strings.TrimSpace(form.BaseURL))
			if parseErr != nil || u.Hostname() == "" {
				return web.Invalid("base_url", "Enter the HTTPS address of your GitLab server.")
			}
			ctx, cancel := context.WithTimeout(r, 3*time.Second)
			defer cancel()
			addresses, lookupErr := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
			if lookupErr != nil {
				return web.Invalid("base_url", "Could not resolve GitLab host.")
			}
			for _, address := range addresses {
				ip := address.Unmap()
				if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
					return web.Abort(http.StatusForbidden)
				}
			}
		}
		conn, err = git.AddGitLab(r, form.Name, form.BaseURL, form.Secret)
	}
	if errors.Is(err, gitsource.ErrInvalid) {
		return web.Invalid("name", strings.TrimPrefix(err.Error(), gitsource.ErrInvalid.Error()+": "))
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a Git connection with this name already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	recordAdded(r, conn.ID, conn.Name)
	return web.RedirectRoute("git.index")
}

func recordAdded(r *web.Request, id, name string) {
	user := models.CurrentUser(r)
	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "git_source.add",
		TargetType: "git_source",
		TargetID:   id,
		TargetName: name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "git_source.add", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "git_sources",
			ID:       id,
		})
	}
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	if err := st.InOrg(r, store.KindGitSource, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	conn, err := st.GetGitConnection(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := st.DeleteGitConnection(r, conn.ID); errors.Is(err, store.ErrConflict) {
		return web.Invalid("connection", "an app still uses this Git connection; change or delete the app first")
	} else if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "git_source.remove",
		TargetType: "git_source",
		TargetID:   conn.ID,
		TargetName: conn.Name,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "git_source.remove", "error", err)
	}

	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "git_sources",
			ID:       conn.ID,
		})
	}

	return web.RedirectRoute("git.index")
}
