package apps

import (
	"errors"
	"maps"
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/database"
	"app/internal/store"
	"app/internal/templates"
	"app/services"
)

func databasePrompt(r *web.Request, st *store.Store, app store.App) (inertia.Props, error) {
	tpl, ok := templates.Get(app.Template)
	if !ok || tpl.Database == nil || !slices.ContainsFunc(tpl.DatabaseVariables(), func(key string) bool { return app.Environment[key] == "" }) {
		return nil, nil
	}
	all, err := st.ListDBInstances(r)
	if err != nil {
		return nil, err
	}
	instances := make([]inertia.Props, 0)
	for _, d := range all {
		if d.ProjectID != app.ProjectID || d.Engine != tpl.Database.Engine {
			continue
		}
		catalog, err := st.DatabaseCatalog(r, d.ID)
		if err != nil {
			return nil, err
		}
		users := slices.DeleteFunc(catalog.Users, func(user store.DatabaseUser) bool { return user.External })
		instances = append(instances, inertia.Props{
			"id": d.ID, "name": d.Name, "version": d.Version, "status": d.Status, "default_database": d.DatabaseName,
			"databases": catalog.Databases, "users": users,
		})
	}
	return inertia.Props{"template": tpl.Name, "engine": tpl.Database.Engine, "instances": instances}, nil
}

func ConnectDatabase(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	tpl, ok := templates.Get(app.Template)
	if !ok || tpl.Database == nil {
		return web.Invalid("database", "this app's template uses no database")
	}
	in, err := r.Bind[struct {
		InstanceID string `json:"instance_id"`
		DatabaseID string `json:"database_id"`
		UserID     string `json:"user_id"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.Store(r)
	db, err := st.GetDBInstance(r, in.InstanceID)
	if errors.Is(err, store.ErrNotFound) || err == nil && db.ProjectID != app.ProjectID {
		return web.Invalid("database", "choose a database instance of this app's project")
	}
	if err != nil {
		return web.Fail(err)
	}
	if db.Engine != tpl.Database.Engine {
		return web.Invalid("database", tpl.Name+" needs a "+tpl.Database.Engine+" database")
	}
	fields, fail := selectedDatabase(r, st, db, in.DatabaseID, in.UserID)
	if fail != nil {
		return fail
	}

	env, secrets := tpl.Connect(db.Name, fields)
	input := appInputFrom(app)
	input.Environment, input.EnvMeta = maps.Clone(app.Environment), maps.Clone(app.EnvMeta)
	for key, value := range env {
		input.Environment[key] = value
		if secrets[key] {
			input.EnvMeta[key] = store.EnvVarMeta{Scope: store.EnvScopeRuntime, Secret: true}
		} else {
			delete(input.EnvMeta, key)
		}
	}
	if _, err := st.UpdateApp(r, app.ID, input); err != nil {
		return web.Fail(err)
	}
	notifyApp(r, "app.connect_database", app, db.Name)
	return web.Redirect(appURL(app))
}

func selectedDatabase(r *web.Request, st *store.Store, instance store.DBInstance, databaseID, userID string) (map[string]string, *web.Response) {
	if databaseID == "" && userID == "" {
		return nil, nil
	}
	catalog, err := st.DatabaseCatalog(r, instance.ID)
	if err != nil {
		return nil, web.Fail(err)
	}
	originalDB, originalUser := instance.DatabaseName, instance.Username
	if databaseID != "" {
		idx := slices.IndexFunc(catalog.Databases, func(d store.ManagedDatabase) bool { return d.ID == databaseID })
		if idx == -1 {
			return nil, web.Invalid("database", "choose a database within this instance")
		}
		instance.DatabaseName = catalog.Databases[idx].Name
	}
	if userID != "" {
		idx := slices.IndexFunc(catalog.Users, func(u store.DatabaseUser) bool { return u.ID == userID && !u.External })
		if idx == -1 {
			return nil, web.Invalid("database", "choose a managed database user within this instance")
		}
		instance.Username = catalog.Users[idx].Name
	}
	if instance.DatabaseName == originalDB && instance.Username == originalUser {
		return nil, nil
	}
	pass, err := st.DatabaseUserPassword(r, instance.ID, instance.Username)
	if err != nil {
		return nil, web.Fail(err)
	}
	return database.Connection(instance, map[string]string{"password": pass}), nil
}
