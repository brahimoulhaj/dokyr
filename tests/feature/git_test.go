package feature_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/internal/gitsource"
	"app/internal/secret"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestGitConnectionsCRUDAndRoleCheck(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	logIn(client, owner.Email)

	client.Get("/git").AssertOK().AssertInertia("Git").AssertProp("connections", []any{})

	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	services.From(client.Context()).GitSources = gitsource.New(services.Store(client.Context()), box)
	client.Post("/git", url.Values{"type": {"deploy_key"}, "name": {"Shop key"}}).AssertRedirect("/git")
	client.Get("/git").AssertProp("connections.0.type", "deploy_key")
	conns, err := services.Store(client.Context()).ListGitConnections(client.Context())
	if err != nil || len(conns) != 1 {
		t.Fatalf("expected 1 git connection, got %d err=%v", len(conns), err)
	}

	// Maintainers cannot delete Git connections.
	client.ActingAs(&maintainer).Delete("/git/" + conns[0].ID).AssertForbidden()

	// Owners can delete Git connections.
	client.Delete("/git/" + conns[0].ID).AssertRedirect("/git")
}

func TestGitHubConnectionAndRepositories(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	if err := st.SetSetting(ctx, store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	git := gitsource.New(st, box)
	services.From(ctx).GitSources = git
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app-manifests/abc/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "slug": "demo", "name": "demo", "pem": private})
		case "/app/installations":
			w.Write([]byte(`[{"id":9}]`))
		case "/app/installations/9/access_tokens":
			w.Write([]byte(`{"token":"stub"}`))
		case "/installation/repositories":
			w.Write([]byte(`{"repositories":[{"full_name":"shop/web","default_branch":"main","clone_url":"https://github.com/shop/web.git","private":true}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	git.GitHubAPI = server.URL
	logIn(client, owner.Email)
	start := client.PostJSON("/git/github", map[string]any{"organization": "shop"}).AssertOK()
	var m gitsource.Manifest
	if err := json.Unmarshal([]byte(start.Body), &m); err != nil {
		t.Fatal(err)
	}
	if m.State == "" || m.ActionURL != "https://github.com/organizations/shop/settings/apps/new?state="+m.State || !strings.Contains(m.Manifest, "https://example.com"+gitsource.CallbackPath) {
		t.Fatal("unexpected GitHub manifest")
	}
	callback := gitsource.CallbackPath + "?code=abc&state=" + m.State
	client.WithoutRedirects().Get(callback).AssertRedirect("https://github.com/apps/demo/installations/new")
	conns, err := st.ListGitConnections(ctx)
	if err != nil || len(conns) != 1 || strings.Contains(conns[0].Secret, "PRIVATE KEY") {
		t.Fatal("expected one encrypted connection")
	}
	client.Get("/git").AssertProp("connections.0.install_url", "https://github.com/apps/demo/installations/new")
	client.GetJSON("/git/"+conns[0].ID+"/repositories").AssertOK().AssertJSONPath("0.full_name", "shop/web")
	replay := client.WithoutRedirects().Get(callback)
	if !strings.Contains(replay.Header.Get("Location"), "/git?git_error=") {
		t.Fatal("expected replay to fail")
	}
}
