package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"app/database/factories"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestDeployHookLifecycleAndTrigger(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	st := services.Store(client.Context())

	proj, err := st.CreateProject(client.Context(), "hooks-proj", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), proj.ID, store.AppInput{Name: "web", Image: "nginx:alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}

	secret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), admin.ID, "cli", panelauth.HashToken(secret)); err != nil {
		t.Fatal(err)
	}

	// Unknown deploy hook returns 404.
	client.PostJSON("/api/hooks/deploy/nonexistent", nil).AssertNotFound()

	// Enable hook, trigger it, then disable it.
	res := client.WithHeader("Authorization", "Bearer "+secret).PostJSON("/api/apps/"+app.ID+"/deploy-hook", nil).AssertOK()
	var hook struct {
		Token string `json:"token"`
		Path  string `json:"path"`
	}
	if err := json.Unmarshal([]byte(res.Body), &hook); err != nil || hook.Token == "" {
		t.Fatalf("unexpected hook response: %s", res.Body)
	}

	client.PostJSON(hook.Path, nil).AssertStatus(http.StatusAccepted)

	deps, err := st.ListDeployments(client.Context(), app.ID, 10)
	if err != nil || len(deps) != 1 || deps[0].Trigger != "webhook" {
		t.Fatalf("unexpected deployments after webhook: %+v (%v)", deps, err)
	}

	client.WithHeader("Authorization", "Bearer "+secret).Delete("/api/apps/" + app.ID + "/deploy-hook").AssertNoContent()
	client.PostJSON(hook.Path, nil).AssertNotFound()
}

func TestOAuthServerRegistrationTokenAndRevocation(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	if err := services.Store(client.Context()).SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)

	client.GetJSON("/.well-known/oauth-authorization-server").AssertOK()
	client.GetJSON("/.well-known/oauth-protected-resource").AssertOK()

	regRes := client.PostJSON("/oauth/register", map[string]any{
		"client_name":   "Cursor MCP",
		"redirect_uris": []string{"http://127.0.0.1:8765/callback"},
	}).AssertCreated()
	var reg struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal([]byte(regRes.Body), &reg); err != nil || reg.ClientID == "" {
		t.Fatalf("unexpected register response: %s", regRes.Body)
	}

	verifier := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGH"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authRes := client.PostJSON("/oauth/authorize", map[string]any{
		"response_type":         "code",
		"client_id":             reg.ClientID,
		"redirect_uri":          "http://127.0.0.1:8765/callback",
		"state":                 "state-1234567890",
		"scope":                 "mcp:read mcp:write",
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
		"approve":               true,
	}).AssertOK()
	var approved struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(authRes.Body), &approved); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(approved.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	code := parsed.Query().Get("code")

	tokRes := client.Post("/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {reg.ClientID},
		"redirect_uri":  {"http://127.0.0.1:8765/callback"},
		"code_verifier": {verifier},
	}).AssertOK()
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal([]byte(tokRes.Body), &tokens); err != nil || tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("unexpected token response: %s", tokRes.Body)
	}

	// Refresh rotates the pair.
	rotRes := client.Post("/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {reg.ClientID},
		"refresh_token": {tokens.RefreshToken},
	}).AssertOK()
	var rotated struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal([]byte(rotRes.Body), &rotated); err != nil || rotated.AccessToken == "" {
		t.Fatalf("unexpected rotated response: %s", rotRes.Body)
	}

	// Revoke invalidates the grant.
	client.Post("/oauth/revoke", url.Values{
		"client_id": {reg.ClientID},
		"token":     {rotated.AccessToken},
	}).AssertNoContent()
}

func TestAppDeployHookFiltersBranchAndWatchedPaths(t *testing.T) {
	client := tests.New(t)
	st := services.Store(client.Context())
	project, err := st.CreateProject(client.Context(), "hooks-filter", "")
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(client.Context(), project.ID, store.AppInput{
		Name: "web", SourceType: store.SourceGit, Port: 80, WatchPaths: []string{"services/web/**"},
		Git: store.GitSource{Repository: "https://github.com/example/web", Branch: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	token := panelauth.NewToken()
	if err := st.SetAppDeployHook(client.Context(), app.ID, token); err != nil {
		t.Fatal(err)
	}

	push := func(branch, file string) map[string]any {
		return map[string]any{
			"ref": "refs/heads/" + branch, "after": "1234567890abcdef",
			"commits": []map[string]any{{"modified": []string{file}}},
		}
	}
	hook := "/api/hooks/deploy/" + token
	client.PostJSON(hook, push("other", "services/web/main.go")).AssertOK().AssertJSONPath("status", "ignored")
	client.PostJSON(hook, push("main", "docs/readme.md")).AssertOK().AssertJSONPath("status", "ignored")
	client.PostJSON(hook, push("main", "services/web/main.go")).AssertStatus(http.StatusAccepted)
	client.PostJSON(hook, push("main", "services/web/main.go")).AssertOK().AssertJSONPath("status", "ignored")
	deployments, err := st.ListDeployments(client.Context(), app.ID, 10)
	if err != nil || len(deployments) != 1 || deployments[0].Trigger != "push" {
		t.Fatalf("expected one push deployment, got %d: %v", len(deployments), err)
	}
}
