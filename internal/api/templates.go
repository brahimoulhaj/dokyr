package api

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"panel/internal/database"
	"panel/internal/deploy"
	"panel/internal/store"
	"panel/internal/templates"
)

// templateJSON is a template of the catalog with the names of the variables it sets.
type templateJSON struct {
	templates.Template
	Variables []string `json:"variables"`
	// DatabaseVariables are the ones left empty until a database is connected.
	DatabaseVariables []string `json:"database_variables"`
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, mapSlice(templates.All(), func(t templates.Template) templateJSON {
		// Never null in JSON: a template may set no variable or keep no volume.
		out := templateJSON{Template: t, Variables: append([]string{}, slices.Sorted(maps.Keys(t.Env))...)}
		out.Volumes, out.DatabaseVariables = append([]templates.Volume{}, t.Volumes...), t.DatabaseVariables()
		out.Services = make([]templates.Service, 0, len(t.Services))
		for _, svc := range t.Services {
			svc.Volumes = append([]templates.Volume{}, svc.Volumes...)
			out.Services = append(out.Services, svc)
		}
		return out
	}))
}

// handleCreateFromTemplate creates a template's app with its volumes and variables, and
// its optional services. A requested database is provisioned asynchronously.
// Otherwise the owner can connect an existing instance later.
func (s *Server) handleCreateFromTemplate(w http.ResponseWriter, r *http.Request) {
	tpl, ok := templates.Get(r.PathValue("template"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "template not found")
		return
	}
	var in struct {
		VPC *string `json:"vpc"`

		Name     string `json:"name"`
		Runtime  string `json:"runtime"`
		Database *struct {
			WorkerID string `json:"worker_id"`
		} `json:"database"`
	}
	if !readJSON(w, r, &in) || !validVPC(w, in.VPC) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = tpl.ID
	}
	p, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get project", err, "") {
		return
	}
	stack, err := tpl.Stack(name)
	if err != nil {
		s.internal(w, "template", err)
		return
	}
	if in.VPC != nil && *in.VPC == "" && (in.Database != nil || len(stack) > 1) {
		vpcMismatch(w)
		return
	}
	var instance store.DBInstance
	if in.Database != nil {
		if tpl.Database == nil {
			invalid(w, "this app's template uses no database")
			return
		}
		if !s.requireDatabases(w) || !s.validDatabaseTarget(w, r, in.Database.WorkerID) {
			return
		}
		spec := tpl.Database
		instance = store.DBInstance{VPC: in.VPC, ProjectID: p.ID, Name: name + "-db", Engine: spec.Engine, Version: spec.Version, DatabaseName: spec.Name, Username: spec.Name, MemoryMB: 512, CPULimit: 1, WorkerID: in.Database.WorkerID}
		if s.databaseError(w, database.Validate(instance)) {
			return
		}
		values, _ := tpl.Connect(instance.Name, nil)
		maps.Copy(stack[0].Environment, values)
	}
	for _, app := range stack {
		if msg := appProblem(app.AppInput); msg != "" {
			invalid(w, app.Name+": "+msg)
			return
		}
	}
	var created []store.App
	// All the apps or none: a product with a part missing would not work.
	undo := func() {
		for _, c := range created {
			if err := s.store.DeleteApp(r.Context(), c.ID); err != nil {
				s.log.Error("template cleanup", "app", c.ID, "error", err)
			}
		}
	}
	hosts := map[string]string{}
	for _, app := range stack {
		app.VPC = in.VPC
		a, err := s.store.CreateApp(r.Context(), p.ID, app.AppInput)
		if err != nil {
			undo()
			s.storeError(w, "create app", err, "an app named "+app.Name+" already exists in the project")
			return
		}
		created = append(created, a)
		if !s.initialPlacement(w, r, a, in.Runtime) {
			undo()
			return
		}
		hosts[a.Name] = deploy.AppHost(a.ID)
		hc := store.DefaultHealthCheck()
		if app.NoProbe {
			hc = store.LegacyHealthCheck()
		} else if app.StartPeriod > 0 {
			hc.StartPeriod = app.StartPeriod
		}
		if err := s.store.SetAppHealthCheck(r.Context(), a.ID, hc); err != nil {
			s.log.Error("default health check", "app", a.ID, "error", err)
		}
	}
	// A file names the other apps by their hostnames, known now that they exist.
	for i, app := range stack {
		mounts, changed := templates.Hosts(app.Mounts, hosts)
		if !changed {
			continue
		}
		app.Mounts = mounts
		a, err := s.store.UpdateApp(r.Context(), created[i].ID, app.AppInput)
		if err != nil {
			undo()
			s.storeError(w, "update app", err, "")
			return
		}
		created[i] = a
	}
	if in.Database != nil {
		d, _, err := s.databases.CreateWithOperation(r.Context(), instance)
		if err != nil {
			undo()
			s.databaseError(w, err)
			return
		}
		s.audit(r, "database.create", "database", d.ID, d.Name, d.Engine+":"+d.Version)
	}
	for _, a := range created {
		s.audit(r, "app.create", "app", a.ID, a.Name, "template "+tpl.ID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"app": toAppJSON(created[0])})
}

// handleConnectDatabase fills the database variables of an app made from a template. With
// only instance_id they become references to that instance's own database, read at each
// deploy. With database_id and user_id, for another database or user of the instance, the
// connection is written into the variables, the ones holding the password as secrets.
func (s *Server) handleConnectDatabase(w http.ResponseWriter, r *http.Request) {
	if !s.requireDatabases(w) {
		return
	}
	var in struct {
		InstanceID string `json:"instance_id"`
		DatabaseID string `json:"database_id"`
		UserID     string `json:"user_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	tpl, ok := templates.Get(a.Template)
	if !ok || tpl.Database == nil {
		invalid(w, "this app's template uses no database")
		return
	}
	d, err := s.store.GetDBInstance(r.Context(), in.InstanceID)
	if err != nil || a.VPC == nil && d.ProjectID != a.ProjectID && !d.Shared {
		invalid(w, "choose a database instance of this app's project")
		return
	}
	appNet, ae := s.store.WorkloadNetwork(r.Context(), a.ProjectID, a.ID, a.VPC)
	dbNet, de := s.store.WorkloadNetwork(r.Context(), d.ProjectID, d.ID, d.VPC)
	if ae != nil || de != nil || appNet != dbNet || !store.SameNetwork(a.ProjectID, a.VPC, d.ProjectID, d.VPC) {
		if !d.Shared {
			vpcMismatch(w)
			return
		}
		if s.databaseError(w, database.CheckReference(r.Context(), s.store, a, d)) {
			return
		}
	}
	if d.Engine != tpl.Database.Engine {
		invalid(w, tpl.Name+" needs a "+tpl.Database.Engine+" database")
		return
	}
	catalog, err := s.databases.Catalog(r.Context(), d.ID)
	if s.databaseError(w, err) {
		return
	}
	dbName, user := d.DatabaseName, d.Username
	for _, db := range catalog.Databases {
		if db.ID == in.DatabaseID {
			dbName = db.Name
		}
	}
	for _, u := range catalog.Users {
		if u.ID == in.UserID {
			user = u.Name
		}
	}
	var fields map[string]string
	detail := d.Name
	if dbName != d.DatabaseName || user != d.Username {
		password, err := s.store.DatabaseUserPassword(r.Context(), d.ID, user)
		if s.storeError(w, "user credentials", err, "") {
			return
		}
		other := d
		other.Username, other.DatabaseName = user, dbName
		fields = database.Connection(other, map[string]string{"password": password})
		detail = d.Name + ": " + user + " → " + dbName
	}
	env, secret := tpl.Connect(d.Name, fields)
	input := store.AppInput{
		Mounts: a.Mounts, Processes: a.Processes, Environment: maps.Clone(a.Environment), EnvMeta: maps.Clone(a.EnvMeta), EnvOrder: a.EnvOrder, Name: a.Name, SourceType: a.SourceType, Image: a.Image, RegistryID: a.RegistryID, Git: a.Git,
		StartCommand: a.StartCommand, Port: a.Port, CPULimit: a.CPULimit, MemoryMB: a.MemoryMB, Ports: a.Ports, Aliases: a.Aliases,
	}
	for key, value := range env {
		input.Environment[key] = value
		if secret[key] {
			input.EnvMeta[key] = store.EnvVarMeta{Scope: store.EnvScopeRuntime, Secret: true}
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
