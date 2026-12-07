package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// bearerTransport adds a token to every request of an MCP client.
type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpSession connects an MCP client to the panel with a bearer token.
func (e *env) mcpSession(token string) *mcp.ClientSession {
	e.t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   e.url + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token}},
	}, nil)
	if err != nil {
		e.t.Fatalf("mcp connect: %v", err)
	}
	e.t.Cleanup(func() { cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// callTool calls a tool and answers its text and whether it is an error.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

func TestMCPWithAPIToken(t *testing.T) {
	e := newEnv(t)
	e.signIn()

	// No token: a 401 the client can act on. Without an HTTPS domain there is no OAuth
	// server to point at, so the challenge names none.
	code, _ := e.bearer("", "POST", "/mcp", map[string]any{})
	if code != 401 {
		t.Fatalf("no token = %d", code)
	}
	if code, _ := e.bearer("dokyr_nope", "POST", "/mcp", map[string]any{}); code != 401 {
		t.Fatalf("bad token = %d", code)
	}

	tok := e.must(201, "POST", "/api/tokens", map[string]any{"name": "agent"})
	cs := e.mcpSession(tok["token"].(string))

	names := toolNames(t, cs)
	for _, want := range []string{"whoami", "list_projects", "create_app", "deploy_app", "delete_app", "api_request"} {
		if !slices.Contains(names, want) {
			t.Fatalf("owner tools miss %s: %v", want, names)
		}
	}

	if out, isErr := callTool(t, cs, "whoami", nil); isErr || !strings.Contains(out, `"role":"owner"`) {
		t.Fatalf("whoami = %s %v", out, isErr)
	}
	out, isErr := callTool(t, cs, "create_project", map[string]any{"name": "Shop"})
	if isErr {
		t.Fatalf("create_project = %s", out)
	}
	var p struct{ ID string }
	_ = json.Unmarshal([]byte(out), &p)
	out, isErr = callTool(t, cs, "create_app", map[string]any{"project_id": p.ID, "name": "web", "source_type": "image", "image": "nginx:1", "port": 80})
	if isErr {
		t.Fatalf("create_app = %s", out)
	}
	if out, isErr := callTool(t, cs, "list_apps", map[string]any{"project_id": p.ID}); isErr || !strings.Contains(out, `"name":"web"`) {
		t.Fatalf("list_apps = %s %v", out, isErr)
	}
	// Errors of the API come back as tool errors the model can read.
	if out, isErr := callTool(t, cs, "get_app", map[string]any{"app_id": "missing"}); !isErr || !strings.Contains(out, "404") {
		t.Fatalf("get missing app = %s %v", out, isErr)
	}

	// The escape hatch reaches any endpoint, with the same rules: a session-only endpoint
	// refuses, as it does to the API token itself.
	if out, isErr := callTool(t, cs, "api_request", map[string]any{"method": "GET", "path": "/api/projects"}); isErr || !strings.Contains(out, "Shop") {
		t.Fatalf("api_request projects = %s %v", out, isErr)
	}
	if out, isErr := callTool(t, cs, "api_request", map[string]any{"method": "GET", "path": "/api/tokens"}); !isErr || !strings.Contains(out, "session_required") {
		t.Fatalf("api_request tokens = %s %v", out, isErr)
	}
	if out, isErr := callTool(t, cs, "api_request", map[string]any{"method": "GET", "path": "/mcp"}); !isErr {
		t.Fatalf("api_request outside the API = %s", out)
	}

	// The activity log names the token that acted.
	if actors := e.eventActors(); !strings.Contains(actors, "a@b.co (token agent)") {
		t.Fatalf("actors = %s", actors)
	}

	// A revoked token stops at once.
	e.must(204, "DELETE", "/api/tokens/"+tok["id"].(string), nil)
	if code, _ := e.bearer(tok["token"].(string), "POST", "/mcp", map[string]any{}); code != 401 {
		t.Fatalf("revoked token = %d", code)
	}
}

func TestMCPFollowsRoles(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	maint := e.join("maint@b.co", "maintainer")
	p := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})
	app := e.must(201, "POST", "/api/projects/"+p["id"].(string)+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})

	tok := maint.must(201, "POST", "/api/tokens", map[string]any{"name": "agent"})
	cs := e.mcpSession(tok["token"].(string))

	// A maintainer's agent is not offered what the role cannot do...
	names := toolNames(t, cs)
	for _, hidden := range []string{"delete_app", "delete_project", "delete_database", "delete_route"} {
		if slices.Contains(names, hidden) {
			t.Fatalf("maintainer sees %s", hidden)
		}
	}
	// ...and the API refuses it anyway when asked another way.
	out, isErr := callTool(t, cs, "api_request", map[string]any{"method": "DELETE", "path": "/api/apps/" + app["id"].(string)})
	if !isErr || !strings.Contains(out, "403") {
		t.Fatalf("maintainer delete through api_request = %s %v", out, isErr)
	}
	// It still does what a maintainer may.
	if out, isErr := callTool(t, cs, "update_project", map[string]any{"project_id": p["id"], "name": "Store"}); isErr {
		t.Fatalf("update_project = %s", out)
	}
}

// oauthEnv is a panel that answers OAuth: its public URL is the test server, which the
// panel accepts on a loopback address.
func oauthEnv(t *testing.T) *env {
	e := newEnv(t)
	e.srv.SetAuthPublicURL(e.url)
	e.signIn()
	return e
}

// form posts a form and decodes the JSON answer.
func (e *env) form(path string, values url.Values) (int, map[string]any) {
	e.t.Helper()
	res, err := http.PostForm(e.url+path, values)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return res.StatusCode, out
}

func pkce(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestMCPOAuth(t *testing.T) {
	e := oauthEnv(t)
	resource := e.url + "/mcp"

	// Discovery: the 401 names the resource metadata, which names the panel as issuer.
	req, _ := http.NewRequest("POST", resource, strings.NewReader("{}"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	challenge := res.Header.Get("WWW-Authenticate")
	if res.StatusCode != 401 || !strings.Contains(challenge, `resource_metadata="`+e.url+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("challenge = %d %q", res.StatusCode, challenge)
	}
	if prm := e.must(200, "GET", "/.well-known/oauth-protected-resource/mcp", nil); prm["resource"] != resource {
		t.Fatalf("resource metadata = %v", prm)
	}
	meta := e.must(200, "GET", "/.well-known/oauth-authorization-server", nil)
	if meta["issuer"] != e.url || meta["token_endpoint"] != e.url+"/oauth/token" || meta["client_id_metadata_document_supported"] != true {
		t.Fatalf("server metadata = %v", meta)
	}

	// Dynamic registration: public clients only; redirect URIs that could run code or
	// leave over plain HTTP are refused.
	for _, bad := range []string{"javascript:alert(1)", "http://evil.example.com/cb", "https://x.example.com/cb#frag"} {
		if code, _ := e.call("POST", "/oauth/register", map[string]any{"client_name": "x", "redirect_uris": []string{bad}}); code != 400 {
			t.Fatalf("register %s = %d", bad, code)
		}
	}
	code, reg := e.call("POST", "/oauth/register", map[string]any{"client_name": "Claude Code", "redirect_uris": []string{"http://localhost/callback"}})
	if code != 201 || reg["token_endpoint_auth_method"] != "none" {
		t.Fatalf("register = %d %v", code, reg)
	}
	clientID := reg["client_id"].(string)
	verifier := strings.Repeat("v", 50)
	authz := map[string]any{
		"response_type": "code", "client_id": clientID, "redirect_uri": "http://localhost:43210/callback",
		"state": "st-123", "code_challenge": pkce(verifier), "code_challenge_method": "S256", "resource": resource,
	}

	// The consent page needs the user's browser session; an API token cannot approve.
	tok := e.must(201, "POST", "/api/tokens", map[string]any{"name": "t"})
	if code, _ := e.bearer(tok["token"].(string), "POST", "/api/oauth/authorize", authz); code != 403 {
		t.Fatalf("approve with a token = %d", code)
	}
	// An unregistered redirect is shown on the page, never followed.
	bad := with(authz, "redirect_uri", "https://evil.example.com/cb")
	if got := e.must(200, "POST", "/api/oauth/authorize/check", bad); got["error"] == nil || got["redirect"] != nil {
		t.Fatalf("check bad redirect = %v", got)
	}
	if got := e.must(200, "POST", "/api/oauth/authorize/check", authz); got["client_name"] != "Claude Code" || got["scope"] != "write" {
		t.Fatalf("check = %v", got)
	}
	// Denying sends the user back with access_denied.
	denied := e.must(200, "POST", "/api/oauth/authorize", with(authz, "approve", false))
	if !strings.Contains(denied["redirect"].(string), "error=access_denied") {
		t.Fatalf("deny = %v", denied)
	}

	exchange := func(redirect, verifier string) (int, map[string]any) {
		u, _ := url.Parse(redirect)
		if u.Query().Get("state") != "st-123" || u.Query().Get("iss") != e.url {
			t.Fatalf("redirect = %s", redirect)
		}
		return e.form("/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {u.Query().Get("code")},
			"redirect_uri": {"http://localhost:43210/callback"}, "client_id": {clientID}, "code_verifier": {verifier}, "resource": {resource}})
	}

	// A wrong verifier burns the code.
	approved := e.must(200, "POST", "/api/oauth/authorize", with(authz, "approve", true))
	if code, _ := exchange(approved["redirect"].(string), strings.Repeat("w", 50)); code != 400 {
		t.Fatalf("wrong verifier = %d", code)
	}
	if code, _ := exchange(approved["redirect"].(string), verifier); code != 400 {
		t.Fatalf("code reused = %d", code)
	}

	approved = e.must(200, "POST", "/api/oauth/authorize", with(authz, "approve", true))
	code, tokens := exchange(approved["redirect"].(string), verifier)
	if code != 200 || tokens["token_type"] != "Bearer" || tokens["scope"] != "mcp:read mcp:write" {
		t.Fatalf("token = %d %v", code, tokens)
	}
	access, refresh := tokens["access_token"].(string), tokens["refresh_token"].(string)

	// The access token works at /mcp, as the user, and only there.
	cs := e.mcpSession(access)
	if out, isErr := callTool(t, cs, "create_project", map[string]any{"name": "Agents"}); isErr {
		t.Fatalf("create_project over OAuth = %s", out)
	}
	if code, _ := e.bearer(access, "GET", "/api/projects", nil); code != 401 {
		t.Fatalf("access token on the API = %d", code)
	}
	if actors := e.eventActors(); !strings.Contains(actors, "a@b.co (token Claude Code via MCP)") {
		t.Fatalf("actors = %s", actors)
	}

	// Refresh rotates both tokens; the old refresh token used again revokes the grant.
	refreshWith := func(rt string) (int, map[string]any) {
		return e.form("/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {clientID}})
	}
	code, rotated := refreshWith(refresh)
	if code != 200 || rotated["refresh_token"] == refresh {
		t.Fatalf("refresh = %d %v", code, rotated)
	}
	if code, _ := e.bearer(access, "POST", "/mcp", map[string]any{}); code != 401 {
		t.Fatalf("old access token after refresh = %d", code)
	}
	if code, _ := refreshWith(refresh); code != 400 {
		t.Fatalf("reused refresh = %d", code)
	}
	if code, _ := refreshWith(rotated["refresh_token"].(string)); code != 400 {
		t.Fatalf("grant should be revoked after reuse, refresh = %d", code)
	}
	if grants := e.list("/api/oauth/grants"); len(grants) != 0 {
		t.Fatalf("grants after reuse = %v", grants)
	}
}

func TestMCPOAuthReadOnly(t *testing.T) {
	e := oauthEnv(t)
	code, reg := e.call("POST", "/oauth/register", map[string]any{"client_name": "Reader", "redirect_uris": []string{"https://client.example.com/cb"}})
	if code != 201 {
		t.Fatalf("register = %d", code)
	}
	verifier := strings.Repeat("r", 64)
	authz := map[string]any{
		"response_type": "code", "client_id": reg["client_id"], "redirect_uri": "https://client.example.com/cb",
		"code_challenge": pkce(verifier), "code_challenge_method": "S256", "approve": true, "read_only": true,
	}
	approved := e.must(200, "POST", "/api/oauth/authorize", authz)
	u, _ := url.Parse(approved["redirect"].(string))
	code, tokens := e.form("/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {u.Query().Get("code")},
		"redirect_uri": {"https://client.example.com/cb"}, "client_id": {reg["client_id"].(string)}, "code_verifier": {verifier}})
	if code != 200 || tokens["scope"] != "mcp:read" {
		t.Fatalf("token = %d %v", code, tokens)
	}

	cs := e.mcpSession(tokens["access_token"].(string))
	names := toolNames(t, cs)
	if slices.Contains(names, "create_project") || !slices.Contains(names, "list_projects") {
		t.Fatalf("read-only tools = %v", names)
	}
	if out, isErr := callTool(t, cs, "api_request", map[string]any{"method": "POST", "path": "/api/projects", "body": map[string]any{"name": "x"}}); !isErr || !strings.Contains(out, "read only") {
		t.Fatalf("read-only write = %s %v", out, isErr)
	}
	if out, isErr := callTool(t, cs, "list_projects", nil); isErr {
		t.Fatalf("read-only list = %s", out)
	}

	// The user sees the connection and revokes it.
	grants := e.list("/api/oauth/grants")
	if len(grants) != 1 || grants[0]["client_name"] != "Reader" || grants[0]["scope"] != "read" {
		t.Fatalf("grants = %v", grants)
	}
	e.must(204, "DELETE", "/api/oauth/grants/"+grants[0]["id"].(string), nil)
	if code, _ := e.bearer(tokens["access_token"].(string), "POST", "/mcp", map[string]any{}); code != 401 {
		t.Fatalf("revoked grant = %d", code)
	}
}

func TestOAuthNeedsHTTPSDomain(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	// The test server is on 127.0.0.1 but the panel was not told so: like a panel on a
	// bare IP over HTTP, it offers no OAuth, and the MCP info says to use a token.
	e.must(404, "GET", "/.well-known/oauth-authorization-server", nil)
	if info := e.must(200, "GET", "/api/mcp", nil); info["oauth"] != false || info["url"] != e.url+"/mcp" {
		t.Fatalf("mcp info = %v", info)
	}
}

func TestRedirectURIs(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback": true,
		"http://localhost:3000/callback":          true,
		"http://127.0.0.1/cb":                     true,
		"cursor://anysphere.cursor-mcp/oauth":     true,
		"http://example.com/cb":                   false,
		"javascript:alert(1)":                     false,
		"data:text/html,x":                        false,
		"https://user:pw@x.example.com/cb":        false,
		"https:///nohost":                         false,
	} {
		if got := validRedirectURI(raw); got != want {
			t.Errorf("validRedirectURI(%q) = %v", raw, got)
		}
	}
	if !redirectMatches("http://localhost/callback", "http://localhost:51234/callback") {
		t.Error("a loopback redirect should match on any port")
	}
	if redirectMatches("https://a.example.com/cb", "https://a.example.com/cb2") || redirectMatches("http://localhost/cb", "http://localhost:1/other") {
		t.Error("redirects must match exactly")
	}
}

// with copies m with one key set.
func with(m map[string]any, k string, v any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for key, val := range m {
		out[key] = val
	}
	out[k] = v
	return out
}

// The log and deployment tools read a stream and a plain-text log, not JSON.
func TestMCPLogs(t *testing.T) {
	e := newEnv(t)
	appID, container := e.deployedApp()
	e.ex.AddLog(container, "stdout", "hello from the app")
	e.ex.AddLog(container, "stderr", "a warning")

	cs := e.mcpSession(e.must(201, "POST", "/api/tokens", map[string]any{"name": "agent"})["token"].(string))
	out, isErr := callTool(t, cs, "get_app_logs", map[string]any{"app_id": appID, "tail": 10})
	if isErr || !strings.Contains(out, "hello from the app") || !strings.Contains(out, "a warning") {
		t.Fatalf("get_app_logs = %q %v", out, isErr)
	}
	deps := e.list("/api/apps/" + appID + "/deployments")
	out, isErr = callTool(t, cs, "get_deployment_log", map[string]any{"deployment_id": deps[0]["id"], "tail": 1})
	if isErr || strings.Count(out, "\n") != 1 || !strings.Contains(out, "earlier lines left out") {
		t.Fatalf("get_deployment_log = %q %v", out, isErr)
	}
}

// A client known by the URL of its metadata document: the panel fetches the document and
// trusts the redirect URIs it lists, and nothing else.
func TestOAuthClientMetadataDocument(t *testing.T) {
	e := oauthEnv(t)
	doc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id": "https://" + r.Host + r.URL.Path, "client_name": "Doc Client",
			"redirect_uris": []string{"https://client.example.com/cb"},
		})
	}))
	t.Cleanup(doc.Close)
	e.srv.authHTTPClient = doc.Client()

	clientID := doc.URL + "/oauth/client.json"
	authz := map[string]any{
		"response_type": "code", "client_id": clientID, "redirect_uri": "https://client.example.com/cb",
		"code_challenge": pkce(strings.Repeat("d", 50)), "code_challenge_method": "S256",
	}
	if got := e.must(200, "POST", "/api/oauth/authorize/check", authz); got["client_name"] != "Doc Client" || got["verified"] != true {
		t.Fatalf("check = %v", got)
	}
	if got := e.must(200, "POST", "/api/oauth/authorize/check", with(authz, "redirect_uri", "https://other.example.com/cb")); got["error"] != "redirect_mismatch" {
		t.Fatalf("check other redirect = %v", got)
	}
	// A document whose client_id is not its own URL is refused.
	if got := e.must(200, "POST", "/api/oauth/authorize/check", with(authz, "client_id", doc.URL+"/x?y")); got["error"] != "unknown_client" {
		t.Fatalf("check mismatched document = %v", got)
	}
}

// The real fetcher never reaches the server's own networks.
func TestPublicHTTPClientRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	t.Cleanup(srv.Close)
	if res, err := publicHTTPClient().Get(srv.URL); err == nil {
		res.Body.Close()
		t.Fatal("a loopback address was reached")
	}
}
