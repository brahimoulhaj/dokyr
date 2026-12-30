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
	if s.storeError(w, "get project", err, "") || !s.placeIn(w, r, p.ID, &in.VPC) {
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
		if !s.mayMount(w, r, store.AppInput{}, app.AppInput) {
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
	writeJSON(w, http.StatusCreated, map[string]any{"app": toAppJSON(created[0]), "apps": mapSlice(created, toAppJSON)})
}
