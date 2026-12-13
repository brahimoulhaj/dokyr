package feature_test

import (
	"net/url"
	"testing"

	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestOnDemandTenantCertificate(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	st := services.Store(ctx)
	project, err := st.CreateProject(ctx, "tenant", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(ctx, project.ID, store.AppInput{Name: "web", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	const host = "*.myapp.localhost"
	if _, err := st.CreateRoute(ctx, store.RouteInput{Hostname: host, AppID: app.ID, Path: "/"}); err != nil {
		t.Fatal(err)
	}
	ask := func(domain string, status int) {
		t.Helper()
		c.WithoutRedirects().Get("/api/proxy/ask?domain=" + url.QueryEscape(domain)).AssertStatus(status)
	}
	ask("ddd.myapp.localhost", 200)
	ask("AAA.MyApp.Localhost.", 200)
	for _, domain := range []string{"", "myapp.localhost", "x.ddd.myapp.localhost", host, "ddd.other.localhost", "ddd.myapp.localhost:8444"} {
		ask(domain, 403)
	}
	if err := st.SetHostTLS(ctx, host, store.TLSHTTPOnly); err != nil {
		t.Fatal(err)
	}
	ask("ddd.myapp.localhost", 403)
}
