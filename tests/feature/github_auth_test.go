package feature_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/handlers/githubauth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubGitHub(t *testing.T, subjectID int64, login string) {
	t.Helper()
	prev := githubauth.HTTPClient
	t.Cleanup(func() { githubauth.HTTPClient = prev })

	githubauth.HTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.String() {
			case "https://github.com/login/oauth/access_token":
				body := `{"access_token":"gho_test_token"}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			case "https://api.github.com/user":
				b, _ := json.Marshal(map[string]any{"id": subjectID, "login": login})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(b))),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
		}),
	}
}

func TestLoginMethodsReflectPanelOriginAndGitHubConfig(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}

	client.Get("/login").
		AssertOK().
		AssertProp("passkeys", true).
		AssertProp("github", false)

	client.GetJSON("/api/auth/methods").
		AssertOK().
		AssertJSON(map[string]any{"passkeys": true, "github": false, "origin": "https://example.com"})

	if err := st.SetGitHubLoginConfig(client.Context(), store.GitHubLoginConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
	}); err != nil {
		t.Fatal(err)
	}

	client.Get("/login").
		AssertOK().
		AssertProp("passkeys", true).
		AssertProp("github", true)
}

func TestGitHubLoginFlowSignsInLinkedUser(t *testing.T) {
	stubGitHub(t, 4242, "octocat")

	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGitHubLoginConfig(client.Context(), store.GitHubLoginConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkGitHub(client.Context(), user.ID, "4242", "octocat"); err != nil {
		t.Fatal(err)
	}

	start := client.PostJSON("/api/auth/github/start", map[string]any{}).AssertOK()
	var started struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(start.Body), &started); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(started.URL)
	if err != nil {
		t.Fatal(err)
	}
	state := parsed.Query().Get("state")
	if state == "" || parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected authorize URL: %s", started.URL)
	}

	// Wrong state redirects to login with auth_error.
	other := tests.New(t)
	other.Create(factories.User)
	other.WithoutRedirects().
		Get(githubauth.CallbackPath + "?state=wrong&code=abc").
		AssertRedirect("/login?auth_error=github")

	// Valid callback signs the linked user in.
	client.WithoutRedirects().
		Get(githubauth.CallbackPath + "?state=" + url.QueryEscape(state) + "&code=abc").
		AssertRedirect("/").
		AssertAuthenticatedAs(&user)
}

func TestGitHubLinkingRequiresCurrentPassword(t *testing.T) {
	stubGitHub(t, 7777, "linked-user")

	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGitHubLoginConfig(client.Context(), store.GitHubLoginConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
	}); err != nil {
		t.Fatal(err)
	}

	logIn(client, user.Email)

	client.PostJSON("/api/auth/github/start", map[string]any{"link": true, "password": "wrong"}).
		AssertStatus(http.StatusUnauthorized)

	start := client.PostJSON("/api/auth/github/start", map[string]any{"link": true, "password": "password"}).AssertOK()
	var started struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(start.Body), &started); err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(started.URL)
	state := parsed.Query().Get("state")

	client.WithoutRedirects().
		Get(githubauth.CallbackPath + "?state=" + url.QueryEscape(state) + "&code=abc").
		AssertRedirect("/settings?tab=security")

	identity, err := st.GitHubIdentity(client.Context(), user.ID)
	if err != nil || identity == nil || identity.Login != "linked-user" {
		t.Fatalf("expected linked GitHub identity, got %+v err=%v", identity, err)
	}
}

func TestSettingsGitHubSetup(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	logIn(client, user.Email)
	start := client.PostJSON("/api/auth/github/start", map[string]any{"link": true, "password": "password"}).AssertOK()
	var info struct {
		Action   string `json:"action_url"`
		Manifest string `json:"manifest"`
	}
	if err := json.Unmarshal([]byte(start.Body), &info); err != nil {
		t.Fatal(err)
	}
	action, err := url.Parse(info.Action)
	if err != nil || action.Host != "github.com" || action.Query().Get("state") == "" || !strings.Contains(info.Manifest, "https://example.com"+githubauth.SetupCallbackPath) {
		t.Fatal("missing GitHub setup redirect or state")
	}
	prev := githubauth.HTTPClient
	t.Cleanup(func() { githubauth.HTTPClient = prev })
	githubauth.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.github.com/app-manifests/test-code/conversions" || r.Method != "POST" {
			t.Fatal("unexpected manifest exchange")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"id":42,"client_id":"app-id","client_secret":"test-secret"}`))}, nil
	})}
	callback := githubauth.SetupCallbackPath + "?code=test-code&state=" + url.QueryEscape(action.Query().Get("state"))
	client.WithoutRedirects().Get(callback).AssertStatus(302)
	cfg, err := st.GitHubLoginConfig(client.Context())
	if err != nil || cfg.ClientID != "app-id" {
		t.Fatal("GitHub setup did not persist credentials")
	}
	client.WithoutRedirects().Get(callback).AssertRedirect("/settings?tab=security&auth_error=github")
}
