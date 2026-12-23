package cliapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/database/migrations"
	"app/handlers/cliauth"
	"app/handlers/queue"
	panelauth "app/internal/auth"
	"app/internal/brand"
	"app/internal/startup"
	"app/internal/store"
	"app/models"
	"app/services"
)

// APIVersion is the version of the HTTP API reported by GET /api/meta.
const APIVersion = 1

func Meta(r *web.Request) *web.Response {
	setupRequired, _ := services.Accounts(r).SetupRequired(r)
	return web.JSON(map[string]any{
		"version":        brand.Version,
		"api_version":    APIVersion,
		"brand":          brand.Name,
		"setup_required": setupRequired,
	})
}

// Health is what an update waits for before it removes the previous panel, so a database this
// version cannot use is not healthy.
func Health(r *web.Request) *web.Response {
	if pending, err := startup.PendingOn(r, db.From(r), migrations.All); err != nil || pending {
		slog.ErrorContext(r, "unhealthy: the database is unavailable or not migrated", "error", err)
		return web.JSON(map[string]bool{"ok": false}).WithStatus(http.StatusServiceUnavailable)
	}
	return web.JSON(map[string]bool{"ok": true})
}

type cliTokenInput struct {
	Code     string `json:"code"`
	Verifier string `json:"verifier"`
}

func CLIToken(r *web.Request) *web.Response {
	in, err := r.Bind[cliTokenInput]()
	if err != nil {
		return web.Fail(err)
	}

	grant, ok := cliauth.TakeGrant(date.Now(r), strings.TrimSpace(in.Code))
	if !ok {
		return web.JSON(map[string]string{
			"error":   "invalid_grant",
			"message": "this sign-in code is not valid or has expired; run the login command again",
		}).WithStatus(http.StatusUnauthorized)
	}

	sum := sha256.Sum256([]byte(in.Verifier))
	derived := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(derived), []byte(grant.Challenge)) != 1 {
		return web.JSON(map[string]string{
			"error":   "invalid_grant",
			"message": "this sign-in code is not valid or has expired; run the login command again",
		}).WithStatus(http.StatusUnauthorized)
	}

	st := services.Store(r)
	scoped := store.WithOrg(r.Context(), grant.OrgID)
	u, err := st.GetUserByID(scoped, grant.UserID)
	if err != nil {
		return web.Fail(err)
	}

	secret := brand.Slug + "_" + panelauth.NewToken()
	tok, err := st.CreateAPIToken(scoped, grant.UserID, "CLI: "+grant.Device, panelauth.HashToken(secret))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"id":     tok.ID,
		"token":  secret,
		"email":  u.Email,
		"org_id": grant.OrgID,
	})
}

func Me(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	orgID := store.OrgFrom(r.Context())
	orgName := ""
	if org, err := services.Store(r).GetOrganization(r, orgID); err == nil {
		orgName = org.Name
	}

	return web.JSON(map[string]any{
		"id":       user.ID,
		"email":    user.Email,
		"role":     user.Role,
		"org_id":   orgID,
		"org_name": orgName,
	})
}

func CLILogout(r *web.Request) *web.Response {
	tok := TokenFromContext(r.Context())
	if tok == nil {
		return web.JSON(map[string]string{"error": "token_required", "message": "this endpoint ends an API token; a browser session signs out at /logout"}).WithStatus(http.StatusBadRequest)
	}
	user := models.CurrentUser(r)
	if _, err := services.Store(r).DeleteAPIToken(r, user.ID, tok.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return web.Fail(err)
	}
	return web.NoContent()
}

func ListProjects(r *web.Request) *web.Response {
	list, err := services.Store(r).ListProjects(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(list)
}

type createProjectInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func CreateProject(r *web.Request) *web.Response {
	in, err := r.Bind[createProjectInput]()
	if err != nil {
		return web.Fail(err)
	}
	name := strings.TrimSpace(in.Name)
	description := strings.TrimSpace(in.Description)
	if name == "" || len(name) > 64 {
		return web.JSON(map[string]string{"error": "invalid", "message": "name must be 1 to 64 characters"}).WithStatus(http.StatusUnprocessableEntity)
	}
	if len(description) > 500 {
		return web.JSON(map[string]string{"error": "invalid", "message": "description must be at most 500 characters"}).WithStatus(http.StatusUnprocessableEntity)
	}
	proj, err := services.Store(r).CreateProject(r, name, description)
	if errors.Is(err, store.ErrConflict) {
		return web.JSON(map[string]string{"error": "conflict", "message": "a project with this name already exists"}).WithStatus(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(proj).WithStatus(http.StatusCreated)
}

func ListProjectApps(r *web.Request) *web.Response {
	apps, err := services.Store(r).ListApps(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(apps)
}

func ShowApp(r *web.Request) *web.Response {
	a, err := services.Store(r).GetApp(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(a)
}

type createAppInput struct {
	Name  string  `json:"name"`
	Image string  `json:"image"`
	Port  int     `json:"port"`
	VPC   *string `json:"vpc"`
}

func CreateApp(r *web.Request) *web.Response {
	in, err := r.Bind[createAppInput]()
	if err != nil {
		return web.Fail(err)
	}
	if !store.ValidVPC(in.VPC) {
		return web.JSON(map[string]string{"error": "invalid", "message": "vpc must be up to 48 lowercase letters, digits or hyphens, starting with a letter"}).WithStatus(http.StatusUnprocessableEntity)
	}
	port := in.Port
	if port <= 0 {
		port = 80
	}
	a, err := services.Store(r).CreateApp(r, r.PathValue("id"), store.AppInput{
		Name:  strings.TrimSpace(in.Name),
		Image: strings.TrimSpace(in.Image),
		Port:  port,
		VPC:   in.VPC,
	})
	if errors.Is(err, store.ErrConflict) {
		return web.JSON(map[string]string{"error": "conflict", "message": "app already exists"}).WithStatus(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(a).WithStatus(http.StatusCreated)
}

func DeleteApp(r *web.Request) *web.Response {
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		st := services.Store(r)
		if err := st.InOrg(r, store.KindApp, r.PathValue("id")); err != nil {
			return web.Abort(http.StatusNotFound)
		}
		app, err := st.GetApp(r, r.PathValue("id"))
		if err != nil {
			return web.Fail(err)
		}
		id, err := st.QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "app.delete", Resource: app.ID, Label: "Delete " + app.Name, Href: "/projects/" + app.ProjectID})
		if errors.Is(err, store.ErrConflict) {
			return web.Abort(http.StatusConflict)
		}
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]string{"id": id}).WithStatus(http.StatusAccepted)
	}
	if err := services.Store(r).DeleteApp(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

func DeployApp(r *web.Request) *web.Response {
	appID := r.PathValue("id")
	app, err := services.Store(r).GetApp(r, appID)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		dep, _, err := svc.Deployer.DeployOrQueue(r, app.ID, "cli")
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(dep).WithStatus(http.StatusAccepted)
	}
	dep, err := services.Store(r).CreateDeployment(r, app.ID, "cli", app.Image, app.Port, func(id string) string {
		return "/tmp/dokyr-deploy-" + id + ".log"
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(dep).WithStatus(http.StatusAccepted)
}

// Panel answers with the panel's own API, for the calls documented for scripts.
func Panel(r *web.Request) *web.Response {
	token := TokenFromContext(r)
	if token == nil {
		return web.Abort(http.StatusUnauthorized)
	}
	user := models.CurrentUser(r)
	acting := store.User{ID: user.ID, Email: user.Email, Role: string(user.Role), PlatformAdmin: user.PlatformAdmin}
	return web.WrapHandler(services.Panel(r).Token(acting, token))(r)
}

func ListAppRoutes(r *web.Request) *web.Response {
	routes, err := services.Store(r).AppRoutes(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(routes)
}

func ListAppDeployments(r *web.Request) *web.Response {
	deps, err := services.Store(r).ListDeployments(r, r.PathValue("id"), 20)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(deps)
}

func ListActiveDeployments(r *web.Request) *web.Response {
	snap, err := queue.Snapshot(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(snap.Deployments)
}

func ShowDeployment(r *web.Request) *web.Response {
	return queue.ShowDeployment(r)
}

func ListDatabases(r *web.Request) *web.Response {
	dbs, err := services.Store(r).ListDBInstances(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(dbs)
}

func ShowDatabase(r *web.Request) *web.Response {
	db, err := services.Store(r).GetDBInstance(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(db)
}

func DeleteDatabase(r *web.Request) *web.Response {
	if svc := services.From(r); svc != nil && svc.Databases != nil {
		if err := services.Store(r).InOrg(r, store.KindDatabase, r.PathValue("id")); err != nil {
			return web.Abort(http.StatusNotFound)
		}
		op, err := svc.Databases.Enqueue(r, r.PathValue("id"), "delete")
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(op).WithStatus(http.StatusAccepted)
	}
	if err := services.Store(r).DeleteDBInstance(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

func ListGitSources(r *web.Request) *web.Response {
	list, err := services.Store(r).ListGitConnections(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(list)
}

func RegistrySettings(r *web.Request) *web.Response {
	s, err := services.Store(r).GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(s)
}
