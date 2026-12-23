package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestServerOwnerManagesWorkers(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User.State(factories.PlatformAdmin))
	teamOwner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Admin, factories.PlatformAdmin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	for _, path := range []string{"/settings/data/docker/nodes", "/settings/data/docker/migration"} {
		client.ActingAs(&maintainer).GetJSON(path).AssertForbidden()
		client.ActingAs(&teamOwner).GetJSON(path).AssertForbidden()
		client.ActingAs(&admin).GetJSON(path).AssertForbidden()
		if res := client.ActingAs(&owner).GetJSON(path); res.Status == http.StatusForbidden || res.Status == http.StatusNotFound {
			t.Fatalf("GET %s = %d for the server's owner", path, res.Status)
		}
	}
	client.ActingAs(&admin).PostJSON("/settings/data/docker/wireguard/peers", map[string]any{}).AssertForbidden()
	client.ActingAs(&maintainer).PutJSON("/settings/data/docker/nodes/n1/availability", map[string]any{"availability": "drain"}).AssertForbidden()
	// Every member sees the state of Docker on the dashboard.
	if res := client.ActingAs(&maintainer).GetJSON("/settings/data/docker/metrics"); res.Status == http.StatusForbidden {
		t.Fatal("a maintainer cannot read Docker metrics")
	}
}

func TestProjectNetworkBelongsToTheServerOwner(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User.State(factories.PlatformAdmin))
	teamOwner := client.Create(factories.User)
	st := services.Store(client.Context())

	// A project is private unless the server's admin asks for the shared network.
	client.ActingAs(&teamOwner).PostJSON("/projects", map[string]any{"name": "blocked", "private_network": false}).AssertForbidden()
	client.ActingAs(&teamOwner).WithoutRedirects().PostJSON("/projects", map[string]any{"name": "private"}).AssertStatus(302)
	client.ActingAs(&owner).WithoutRedirects().PostJSON("/projects", map[string]any{"name": "shared", "private_network": false}).AssertStatus(302)
	projects, err := st.ListProjects(client.Context())
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects %+v, %v", projects, err)
	}
	for _, p := range projects {
		if p.PrivateNetwork != (p.Name == "private") {
			t.Errorf("%s: private network %v", p.Name, p.PrivateNetwork)
		}
		client.ActingAs(&teamOwner).GetJSON("/settings/data/projects/" + p.ID + "/network").AssertForbidden()
		client.ActingAs(&owner).Get("/projects/"+p.ID).AssertProp("project.private_network", p.PrivateNetwork)
	}
}

func TestVPCPlacement(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	member := client.ActingAs(&maintainer)
	st := services.Store(client.Context())
	proj, err := st.CreateProject(client.Context(), "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	member.PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
		"name": "bad", "port": 80, "source_type": "image", "image": "nginx:alpine", "vpc": "Not Valid",
	}).AssertInvalid("vpc")
	member.WithoutRedirects().PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
		"name": "web", "port": 80, "source_type": "image", "image": "nginx:alpine", "vpc": "edge",
	}).AssertStatus(302)
	apps, err := st.ListApps(client.Context(), proj.ID)
	if err != nil || len(apps) != 1 || apps[0].VPC == nil || *apps[0].VPC != "edge" {
		t.Fatalf("apps %+v, %v", apps, err)
	}
	member.Get("/projects/"+proj.ID+"/apps/"+apps[0].ID).AssertOK().AssertProp("app.vpc", "edge")
	member.GetJSON("/settings/data/vpcs").AssertOK()

	// "" is an isolated app. null, for callers from before VPCs, is the project's network.
	for name, vpc := range map[string]any{"isolated": "", "legacy": nil} {
		member.WithoutRedirects().PostJSON("/projects/"+proj.ID+"/apps", map[string]any{
			"name": name, "port": 80, "source_type": "image", "image": "nginx:alpine", "vpc": vpc,
		}).AssertStatus(302)
	}
	apps, err = st.ListApps(client.Context(), proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range apps {
		if a.Name == "isolated" && (a.VPC == nil || *a.VPC != "") {
			t.Errorf("an isolated app was created on the project's network: %v", a.VPC)
		}
		if a.Name == "legacy" && a.VPC != nil {
			t.Errorf("legacy app has VPC %q", *a.VPC)
		}
	}

	member.WithoutRedirects().PostJSON("/databases", map[string]any{"name": "alone", "engine": "postgres", "project_id": proj.ID, "vpc": ""}).AssertStatus(302)
	dbs, err := st.ListDBInstances(client.Context())
	if err != nil || len(dbs) != 1 || dbs[0].VPC == nil || *dbs[0].VPC != "" {
		t.Fatalf("databases %+v, %v", dbs, err)
	}
	member.PostJSON("/databases", map[string]any{"name": "main", "engine": "postgres", "project_id": proj.ID, "vpc": "Not Valid"}).AssertInvalid("vpc")
}

func TestAgentPagesStayInsideTheTeam(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	member := client.ActingAs(&maintainer)
	st := services.Store(client.Context())
	a, err := st.CreateAgentInstance(client.Context(), store.AgentInstance{Name: "helper", Engine: "hermes", Version: "latest"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/agents").AssertRedirect("/login")
	member.Get("/agents").AssertOK().AssertInertia("agents/Index")
	member.Get("/agents/"+a.ID).AssertOK().AssertInertia("agents/Show").AssertProp("id", a.ID)
	member.Get("/agents/nope").AssertNotFound()
	member.GetJSON("/settings/data/agents/nope").AssertNotFound()
	member.DeleteJSON("/settings/data/agents/"+a.ID, nil).AssertForbidden()
	member.Get("/ws/agents/" + a.ID + "/terminal").AssertForbidden() // no Origin

	other, err := st.CreateOrganization(client.Context(), "Beta", "beta", maintainer.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateAgentInstance(store.WithOrg(client.Context(), other.ID), store.AgentInstance{Name: "spy", Engine: "hermes", Version: "latest"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	member.Get("/agents/" + b.ID).AssertNotFound()
	member.GetJSON("/settings/data/agents/" + b.ID).AssertNotFound()
}

func TestAgentProxyNeedsNoSession(t *testing.T) {
	client := tests.New(t)
	res := client.PostJSON("/api/agent-proxy/none/v1/chat/completions", map[string]any{"model": "x"})
	if res.Status != http.StatusServiceUnavailable && res.Status != http.StatusUnauthorized && res.Status != http.StatusNotFound {
		t.Fatalf("proxy = %d", res.Status)
	}
	if strings.Contains(res.Header.Get("Location"), "/login") {
		t.Fatal("the agent proxy redirects to login")
	}
}
