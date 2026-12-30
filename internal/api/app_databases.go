package api

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"panel/internal/database"
	"panel/internal/store"
	"panel/internal/templates"
)

// appDatabaseJSON is a database of the team as one app sees it.
type appDatabaseJSON struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	ProjectID    string  `json:"project_id"`
	Engine       string  `json:"engine"`
	Version      string  `json:"version"`
	DatabaseName string  `json:"database_name"`
	Username     string  `json:"username"`
	Status       string  `json:"status"`
	DesiredState string  `json:"desired_state"`
	Shared       bool    `json:"shared"`
	VPC          *string `json:"vpc"`
	// Problem is why the app cannot use it: "network", "name" or "shared_network"; empty
	// when it can.
	Problem string `json:"problem"`
	// Join is the network that would put the app within reach of it, for PUT /apps/{id}/vpc.
	Join *string `json:"join"`
	// CanShare says that opening it to all projects would do, for PUT /databases/{id}/sharing.
	CanShare bool `json:"can_share"`
}

// handleAppDatabases lists the databases an app could be connected to: those it reaches once
// deployed, and the others with what stands in the way.
func (s *Server) handleAppDatabases(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	list, err := s.databases.AccessFrom(r.Context(), a)
	if s.databaseError(w, err) {
		return
	}
	// Limited to some projects: their databases, and those every project may use.
	if store.ProjectLimited(r.Context()) {
		visible := []database.AppAccess{}
		for _, d := range list {
			err := s.store.InOrg(r.Context(), store.KindDatabase, d.ID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				s.internal(w, "database access", err)
				return
			}
			if err == nil || d.Shared {
				visible = append(visible, d)
			}
		}
		list = visible
	}
	writeJSON(w, http.StatusOK, mapSlice(list, func(d database.AppAccess) appDatabaseJSON {
		return appDatabaseJSON{ID: d.ID, Name: d.Name, ProjectID: d.ProjectID, Engine: d.Engine, Version: d.Version, DatabaseName: d.DatabaseName,
			Username: d.Username, Status: d.Status, DesiredState: d.DesiredState, Shared: d.Shared, VPC: d.VPC, Problem: d.Problem, Join: d.Join, CanShare: d.CanShare}
	}))
}

// handleConnectDatabase writes the connection to a database into an app's variables: those
// named in variables, or without them the ones of the app's template. For the application
// user of the instance they become references, read at each deploy. For another user
// (user_id) the values are written, the ones holding the password as secrets.
func (s *Server) handleConnectDatabase(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		InstanceID string `json:"instance_id"`
		DatabaseID string `json:"database_id"`
		UserID     string `json:"user_id"`
		// Variables gives the field of the connection each variable receives.
		Variables map[string]string `json:"variables"`
		// Replace lets them take the place of values already there.
		Replace bool `json:"replace"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	tpl, ok := templates.Get(a.Template)
	if len(in.Variables) == 0 && (!ok || tpl.Database == nil) {
		invalid(w, "name the variables that receive the connection")
		return
	}
	for _, field := range in.Variables {
		if !database.ConnectionField(field) {
			invalid(w, "a variable receives one of HOST, PORT, DATABASE, USERNAME, PASSWORD or URL")
			return
		}
	}
	d, err := s.store.GetDBInstance(r.Context(), in.InstanceID)
	if err != nil {
		invalid(w, "choose a database server of this app's project")
		return
	}
	// As the app will be once deployed: that is when the variables are read.
	if err := database.CheckReference(r.Context(), s.store, a.ApplyPendingVPC(), d); err != nil {
		if !d.Shared && !store.SameNetwork(a.ProjectID, a.ApplyPendingVPC().VPC, d.ProjectID, d.VPC) {
			vpcMismatch(w)
			return
		}
		s.databaseError(w, err)
		return
	}
	if len(in.Variables) == 0 && d.Engine != tpl.Database.Engine {
		invalid(w, tpl.Name+" needs a "+tpl.Database.Engine+" database")
		return
	}
	dbName, user, ok := s.connectAs(w, r, d, in.DatabaseID, in.UserID)
	if !ok {
		return
	}
	detail := d.Name
	if dbName != d.DatabaseName || user != d.Username {
		detail += ": " + user + " → " + dbName
	}
	// No reference gives away the password of another user, nor holds every database name.
	var fields map[string]string
	ref, named := database.ReferenceTo(d, dbName)
	if user != d.Username || !named {
		password, err := s.store.DatabaseUserPassword(r.Context(), d.ID, user)
		if s.storeError(w, "user credentials", err, "") {
			return
		}
		other := d
		other.Username, other.DatabaseName = user, dbName
		fields = database.Connection(other, map[string]string{"password": password})
	}
	env, secret := map[string]string{}, map[string]bool{}
	if len(in.Variables) == 0 {
		env, secret = tpl.Connect(ref, fields)
	}
	for key, field := range in.Variables {
		env[key] = "${db." + ref + "." + field + "}"
		if fields != nil {
			env[key], secret[key] = fields[field], field == "PASSWORD" || field == "URL"
		}
	}
	input := savedInput(a)
	if input.Environment == nil {
		input.Environment = map[string]string{}
	}
	if input.EnvMeta == nil {
		input.EnvMeta = map[string]store.EnvVarMeta{}
	}
	if len(in.Variables) > 0 && !in.Replace {
		for _, key := range slices.Sorted(maps.Keys(env)) {
			if old := strings.TrimSpace(input.Environment[key]); old != "" && old != env[key] {
				writeError(w, http.StatusConflict, "variable_exists", "the variable "+key+" already has a value")
				return
			}
		}
	}
	for key, value := range env {
		// A variable the build reads as well goes on doing so.
		scope := store.EnvScopeRuntime
		if meta, ok := input.EnvMeta[key]; ok && len(in.Variables) > 0 {
			scope = meta.Scope
		}
		input.Environment[key] = value
		if secret[key] || scope != store.EnvScopeRuntime {
			input.EnvMeta[key] = store.EnvVarMeta{Scope: scope, Secret: secret[key]}
		} else {
			delete(input.EnvMeta, key)
		}
	}
	if !validApp(w, input) {
		return
	}
	a, err = s.store.UpdateApp(r.Context(), a.ID, input)
	if s.storeError(w, "update app", err, "") {
		return
	}
	s.audit(r, "app.connect_database", "app", a.ID, a.Name, detail)
	writeJSON(w, http.StatusOK, toAppJSON(a))
}

// connectAs is the database and the user an app connects with: the instance's own unless
// others are asked for. The user must have access to the database already.
func (s *Server) connectAs(w http.ResponseWriter, r *http.Request, d store.DBInstance, databaseID, userID string) (name, user string, ok bool) {
	name, user = d.DatabaseName, d.Username
	if databaseID == "" && userID == "" || d.Engine == "redis" {
		return name, user, true
	}
	catalog, err := s.databases.Catalog(r.Context(), d.ID)
	if s.databaseError(w, err) {
		return "", "", false
	}
	db := slices.IndexFunc(catalog.Databases, func(v store.ManagedDatabase) bool {
		return v.ID == databaseID || databaseID == "" && v.Name == d.DatabaseName
	})
	u := slices.IndexFunc(catalog.Users, func(v store.DatabaseUser) bool { return v.ID == userID || userID == "" && v.Initial })
	if db < 0 || u < 0 {
		writeError(w, http.StatusNotFound, "not_found", "database or user not found on this database server")
		return "", "", false
	}
	name, user = catalog.Databases[db].Name, catalog.Users[u].Name
	if catalog.Users[u].External {
		writeError(w, http.StatusConflict, "external_user", "This user was created outside the panel, which does not know its password. Rotate the password to get its connection details")
		return "", "", false
	}
	if !slices.ContainsFunc(catalog.Grants, func(g store.DatabaseGrant) bool {
		return g.UserID == catalog.Users[u].ID && g.DatabaseID == catalog.Databases[db].ID
	}) {
		invalid(w, "the user "+user+" has no access to the database "+name+"; give it access under Databases & users")
		return "", "", false
	}
	return name, user, true
}
