package feature_test

import (
	"net/http"
	"testing"

	"app/database/factories"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestDokployImportWithAnAPIToken(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	st := services.Store(ctx)
	owner := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	token := func(id, name string) string {
		secret := "dokyr_" + panelauth.NewToken()
		if _, err := st.CreateAPIToken(ctx, id, name, panelauth.HashToken(secret)); err != nil {
			t.Fatal(err)
		}
		return "Bearer " + secret
	}
	proj, err := st.CreateProject(ctx, "imported", "")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + proj.ID + "/import/dokploy"
	export := map[string]any{
		"dry_run": true,
		"snapshot": map[string]any{"projects": []any{map[string]any{
			"projectId": "p1", "name": "shop",
			"applications": []any{map[string]any{
				"applicationId": "a1", "name": "web", "appName": "shop-web-1", "sourceType": "docker", "dockerImage": "nginx:alpine",
			}},
		}}},
	}

	client.PostJSON(path, export).AssertUnauthorized()
	client.WithHeader("Authorization", token(owner.ID, "owner")).PostJSON(path, export).AssertOK().AssertSee("shop-web-1")

	member := client.WithHeader("Authorization", token(maintainer.ID, "maintainer"))
	member.PostJSON(path, map[string]any{"url": "http://127.0.0.1:3000", "api_key": "test", "dry_run": true}).AssertForbidden()

	other, err := st.CreateOrganization(ctx, "Other", "other", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := st.CreateProject(store.WithOrg(ctx, other.ID), "theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	member.PostJSON("/api/projects/"+theirs.ID+"/import/dokploy", export).AssertNotFound()

	member.PostJSON("/api/projects/"+proj.ID+"/apps", map[string]any{"name": "bad", "image": "nginx", "vpc": "Not Valid"}).AssertStatus(422)
	member.PostJSON("/api/projects/"+proj.ID+"/apps", map[string]any{"name": "web", "image": "nginx", "vpc": "shop"}).AssertCreated()
	member.GetJSON("/api/vpcs").AssertOK().AssertSee("shop")

	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "idle", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	member.PutJSON("/api/apps/"+app.ID+"/vpc", map[string]any{"vpc": ""}).AssertSuccessful()
	if got, err := st.GetApp(ctx, app.ID); err != nil || got.VPC == nil || *got.VPC != "" {
		t.Fatalf("app %+v, %v", got, err)
	}
	if res := member.PostJSON("/api/apps/"+app.ID+"/stop", nil); res.Status == http.StatusNotFound || res.Status == http.StatusUnauthorized {
		t.Fatalf("stop: %d %s", res.Status, res.Body)
	}
}
