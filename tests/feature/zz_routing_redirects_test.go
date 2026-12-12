package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestRedirectsAreAddedAndRemovedWithTheOriginalRules(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	proj, _ := st.CreateProject(ctx, "shop", "")
	app, err := st.CreateApp(ctx, proj.ID, store.AppInput{Name: "web", SourceType: store.SourceImage, Image: "nginx", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRoute(ctx, store.RouteInput{Hostname: "example.com", Path: "/", AppID: app.ID}); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	client.PostJSON("/redirects", map[string]any{"hostname": "*.example.com", "target": "example.com"}).AssertInvalid("hostname")
	client.PostJSON("/redirects", map[string]any{"hostname": "example.com", "target": "other.com"}).AssertInvalid("hostname")
	client.PostJSON("/redirects", map[string]any{"hostname": "www.example.com", "target": "www.example.com"}).AssertInvalid("target")
	client.PostJSON("/redirects", map[string]any{"hostname": "www.example.com", "target": "example.com", "tls_mode": "x"}).AssertInvalid("tls_mode")

	client.WithoutRedirects().PostJSON("/redirects", map[string]any{"hostname": "www.example.com", "target": "example.com"}).AssertStatus(302)
	client.PostJSON("/redirects", map[string]any{"hostname": "old.example.com", "target": "www.example.com"}).AssertInvalid("target")

	list, err := st.ListRedirects(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("redirects = %v, %v", list, err)
	}
	client.WithoutRedirects().Delete("/redirects/" + list[0].ID).AssertStatus(302)
	if list, _ = st.ListRedirects(ctx); len(list) != 0 {
		t.Fatalf("redirect not removed: %v", list)
	}
}
