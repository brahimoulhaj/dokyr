package gitsources

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/web"

	"app/internal/gitsource"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
	"app/teams"
)

const CallbackPath = gitsource.CallbackPath
const unavailableMessage = "Git connections are not available on this panel"
const setupKey = "git.github.setup"

type setup struct {
	State  string
	Origin string
	User   string
	Team   string
}

func StartGitHub(r *web.Request) *web.Response {
	git := services.From(r).GitSources
	if git == nil {
		return web.JSON(map[string]string{"message": unavailableMessage}).WithStatus(http.StatusServiceUnavailable)
	}
	origin, err := authflow.Origin(r)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusUnprocessableEntity)
	}
	type input struct {
		Organization string `json:"organization"`
	}
	in, err := r.Bind[input]()
	if err != nil {
		return web.Fail(err)
	}
	m, err := git.StartGitHub(origin, in.Organization, "")
	if err != nil {
		return web.JSON(map[string]string{"message": strings.TrimPrefix(err.Error(), gitsource.ErrInvalid.Error()+": ")}).WithStatus(http.StatusUnprocessableEntity)
	}
	r.Session().Put(setupKey, setup{State: m.State, Origin: origin, User: models.CurrentUser(r).ID, Team: teams.FromContext(r).ID})
	return web.JSON(m).WithHeader("Cache-Control", "no-store")
}

func GitHubCallback(r *web.Request) *web.Response {
	fail := func(msg string) *web.Response {
		return web.Redirect("/git?git_error="+url.QueryEscape(msg)).WithHeader("Cache-Control", "no-store")
	}
	git := services.From(r).GitSources
	q := r.URL.Query()
	flow, ok := r.Session().Pull[setup](setupKey)
	origin, err := authflow.Origin(r)
	if git == nil || !ok || err != nil || flow.State != q.Get("state") || flow.User != models.CurrentUser(r).ID || flow.Team != teams.FromContext(r).ID || flow.Origin != origin {
		return fail("Restart GitHub setup in this browser.")
	}
	conn, err := git.FinishGitHub(r, q.Get("code"), flow.State)
	if err != nil {
		return fail("Could not complete GitHub App setup. Start again and confirm the app on GitHub.")
	}
	recordAdded(r, conn.ID, conn.Name)
	return web.Redirect(conn.InstallURL).WithHeader("Cache-Control", "no-store").WithHeader("Referrer-Policy", "no-referrer")
}

func Repositories(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if err := services.Store(r).InOrg(r, store.KindGitSource, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	git := services.From(r).GitSources
	if git == nil {
		return web.Abortf(http.StatusServiceUnavailable, unavailableMessage)
	}
	repos, err := git.Repos(r, id, r.URL.Query().Get("q"))
	if err != nil {
		return gitHostError(err)
	}
	return web.JSON(repos).WithHeader("Cache-Control", "no-store")
}

func Branches(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if err := services.Store(r).InOrg(r, store.KindGitSource, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	git := services.From(r).GitSources
	if git == nil {
		return web.Abortf(http.StatusServiceUnavailable, unavailableMessage)
	}
	branches, err := git.Branches(r, id, r.URL.Query().Get("repo"))
	if err != nil {
		return gitHostError(err)
	}
	return web.JSON(branches).WithHeader("Cache-Control", "no-store")
}

// gitHostError reports a refusal from the Git host; its message names the cause and holds no secret.
func gitHostError(err error) *web.Response {
	if errors.Is(err, gitsource.ErrInvalid) {
		return web.JSON(map[string]string{"message": strings.TrimPrefix(err.Error(), gitsource.ErrInvalid.Error()+": ")}).WithStatus(http.StatusUnprocessableEntity)
	}
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusBadGateway)
}
