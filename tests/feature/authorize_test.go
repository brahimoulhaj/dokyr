package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"app/database/factories"
	"app/handlers/cliauth"
	"app/handlers/oauthauth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func testChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestCLIAuthorizeRequiresLoginAndApprovesOneTimeGrant(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	challenge := testChallenge("cli-verifier-secret-value-123456")
	state := "abcdefghijklmnop123456"

	// Guests are sent to /login first.
	client.Get("/cli/authorize?port=54321&state=" + state + "&challenge=" + challenge).
		AssertRedirect("/login")

	logIn(client, user.Email)

	// Invalid query shows the invalid card.
	client.Get("/cli/authorize?port=80&state=short").
		AssertOK().
		AssertInertia("auth/CliAuthorize").
		AssertProp("valid", false)

	// Valid query renders the approval card.
	client.Get("/cli/authorize?port=54321&state="+state+"&challenge="+challenge+"&device=MacBook&code=ABCD-1234").
		AssertOK().
		AssertInertia("auth/CliAuthorize").
		AssertProp("valid", true).
		AssertProp("device", "MacBook").
		AssertProp("code", "ABCD-1234")

	// Invalid POST is rejected with 422.
	client.PostJSON("/cli/authorize", map[string]any{
		"port":      80,
		"state":     state,
		"challenge": challenge,
	}).AssertStatus(http.StatusUnprocessableEntity)

	// Approving returns a loopback redirect carrying a one-time code.
	res := client.PostJSON("/cli/authorize", map[string]any{
		"port":      54321,
		"state":     state,
		"challenge": challenge,
		"device":    "MacBook",
	}).AssertOK()

	var body struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(body.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Host != "127.0.0.1:54321" || parsed.Path != "/callback" || parsed.Query().Get("state") != state {
		t.Fatalf("unexpected CLI redirect: %s", body.Redirect)
	}
	code := parsed.Query().Get("code")
	grant, ok := cliauth.TakeGrant(time.Now(), code)
	if !ok || grant.UserID != user.ID || grant.OrgID != store.DefaultOrgID || grant.Challenge != challenge || grant.Device != "MacBook" {
		t.Fatalf("unexpected CLI grant: ok=%v grant=%+v", ok, grant)
	}
	if _, again := cliauth.TakeGrant(time.Now(), code); again {
		t.Fatal("CLI grant code was reusable")
	}
}

func TestOAuthAuthorizeValidatesClientAndApprovesOrDenies(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	reg, err := st.SaveOAuthClient(client.Context(), store.OAuthClient{
		ID:           "client-claude-code",
		Name:         "Claude Code",
		RedirectURIs: []string{"http://127.0.0.1/cb"},
	})
	if err != nil {
		t.Fatal(err)
	}

	challenge := testChallenge("oauth-verifier-secret-value-123456")
	redirectURI := "http://127.0.0.1:41234/cb"

	// Guests are redirected to /login.
	client.Get("/oauth/authorize?client_id=" + reg.ID + "&redirect_uri=" + url.QueryEscape(redirectURI)).
		AssertRedirect("/login")

	logIn(client, user.Email)

	// Unknown client and mismatched redirect URI never redirect away; they show an error card.
	client.Get("/oauth/authorize?client_id=unknown&redirect_uri="+url.QueryEscape(redirectURI)).
		AssertOK().
		AssertInertia("auth/OAuthAuthorize").
		AssertProp("problem", "unknown_client")

	client.Get("/oauth/authorize?client_id="+reg.ID+"&redirect_uri="+url.QueryEscape("https://evil.example/cb")).
		AssertOK().
		AssertInertia("auth/OAuthAuthorize").
		AssertProp("problem", "redirect_mismatch")

	// Valid client + bad scope bounces back to the verified client's redirect_uri.
	badScope := client.WithoutRedirects().Get("/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {reg.ID},
		"redirect_uri":          {redirectURI},
		"state":                 {"st-1"},
		"scope":                 {"bogus"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode())
	badScope.AssertStatus(http.StatusSeeOther)
	if loc := badScope.Header.Get("Location"); loc == "" || !containsAll(loc, "http://127.0.0.1:41234/cb", "error=invalid_scope", "state=st-1") {
		t.Fatalf("unexpected error redirect: %q", loc)
	}

	// Valid request renders the consent screen.
	validQuery := url.Values{
		"response_type":         {"code"},
		"client_id":             {reg.ID},
		"redirect_uri":          {redirectURI},
		"state":                 {"st-2"},
		"scope":                 {"mcp:read mcp:write"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	client.Get("/oauth/authorize?"+validQuery.Encode()).
		AssertOK().
		AssertInertia("auth/OAuthAuthorize").
		AssertProp("problem", "").
		AssertProp("client.client_name", "Claude Code").
		AssertProp("client.scope", "write").
		AssertProp("client.role", "owner")

	// Denying returns access_denied redirect.
	denyRes := client.PostJSON("/oauth/authorize", map[string]any{
		"response_type":         "code",
		"client_id":             reg.ID,
		"redirect_uri":          redirectURI,
		"state":                 "st-2",
		"scope":                 "mcp:read mcp:write",
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
		"approve":               false,
	}).AssertOK()
	var answer struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(denyRes.Body), &answer); err != nil {
		t.Fatal(err)
	}
	if !containsAll(answer.Redirect, "error=access_denied", "state=st-2") {
		t.Fatalf("unexpected deny redirect: %s", answer.Redirect)
	}

	// Approving with read_only narrows write to read and issues a one-time code.
	approveRes := client.PostJSON("/oauth/authorize", map[string]any{
		"response_type":         "code",
		"client_id":             reg.ID,
		"redirect_uri":          redirectURI,
		"state":                 "st-2",
		"scope":                 "mcp:read mcp:write",
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
		"approve":               true,
		"read_only":             true,
	}).AssertOK()
	if err := json.Unmarshal([]byte(approveRes.Body), &answer); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(answer.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	rawCode := parsed.Query().Get("code")
	code, ok := oauthauth.TakeCode(time.Now(), rawCode)
	if !ok || code.ClientID != reg.ID || code.UserID != user.ID || code.Scope != store.OAuthScopeRead {
		t.Fatalf("unexpected OAuth code: ok=%v code=%+v", ok, code)
	}
	if _, again := oauthauth.TakeCode(time.Now(), rawCode); again {
		t.Fatal("OAuth code was reusable")
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !containsString(s, sub) {
			return false
		}
	}

	return true
}

func containsString(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}

	return false
}
