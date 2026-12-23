// Package agents serves the AI agent pages, and the two public endpoints the agents'
// own containers and their sign-in providers call.
package agents

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

// The pages read and change agents through the panel API (/settings/data/agents).

func Index(*web.Request) *web.Response {
	return inertia.Render("agents/Index", inertia.Props{})
}

func Show(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if err := services.Store(r).InOrg(r, store.KindAgent, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("agents/Show", inertia.Props{"id": id})
}

// Proxy forwards a managed agent's LLM request. The agent's own token is the only sign-in.
func Proxy(w http.ResponseWriter, r *http.Request) {
	if runtime := services.From(r.Context()).Agents; runtime != nil {
		runtime.ServeProxy(w, r, r.PathValue("id"), r.PathValue("path"))
		return
	}
	http.Error(w, "agent management is unavailable", http.StatusServiceUnavailable)
}

// OAuthCallback lets a browser without a panel session finish signing an agent in.
func OAuthCallback(w http.ResponseWriter, r *http.Request) {
	if runtime := services.From(r.Context()).Agents; runtime != nil {
		runtime.ServeOAuthCallback(w, r, r.PathValue("token"))
		return
	}
	http.Error(w, "agent management is unavailable", http.StatusServiceUnavailable)
}
