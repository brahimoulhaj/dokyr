package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	panelauth "app/internal/auth"
	"app/services"
	"app/tests"
)

func TestMCPEndpointAuthAndOriginChecks(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))

	// Unauthenticated requests get 401 with WWW-Authenticate header.
	res := client.PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	}).AssertUnauthorized()
	if res.Header.Get("WWW-Authenticate") == "" {
		t.Fatal("expected WWW-Authenticate header on 401 /mcp response")
	}

	// Cross-origin browser request is rejected with 403.
	client.WithHeader("Origin", "https://evil.example").
		PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"}).
		AssertForbidden()

	// Valid Bearer token initializes an MCP session.
	st := services.Store(client.Context())
	secret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), admin.ID, "mcp-agent", panelauth.HashToken(secret)); err != nil {
		t.Fatal(err)
	}

	client.WithHeader("Authorization", "Bearer "+secret).
		WithHeader("Accept", "application/json, text/event-stream").
		PostBody("/mcp", "application/json", []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`)).
		AssertOK()

	// GET /api/mcp returns endpoint metadata for authenticated CLI/API clients.
	client.WithHeader("Authorization", "Bearer "+secret).GetJSON("/api/mcp").AssertOK()
}

func TestMCPProductionTools(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	st := services.Store(client.Context())
	secret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), admin.ID, "mcp-test", panelauth.HashToken(secret)); err != nil {
		t.Fatal(err)
	}
	project, err := st.CreateProject(client.Context(), "mcp-test", "")
	if err != nil {
		t.Fatal(err)
	}

	type result struct {
		Tools   []struct{ Name string }
		IsError bool
		Content []struct{ Text string }
	}
	rpc := func(method string, params map[string]any) result {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		res := client.WithHeader("Authorization", "Bearer "+secret).WithHeader("Accept", "application/json, text/event-stream").PostBody("/mcp", "application/json", body).AssertOK()
		var out struct {
			Result result
			Error  any
		}
		if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
			t.Fatal(err)
		}
		if out.Error != nil {
			t.Fatalf("%s: %v", method, out.Error)
		}
		return out.Result
	}
	tools := rpc("tools/list", map[string]any{}).Tools
	if len(tools) != 43 {
		t.Fatalf("got %d tools, want 43", len(tools))
	}
	for name, args := range map[string]map[string]string{
		"whoami": {}, "list_projects": {}, "get_project": {"project_id": project.ID}, "list_apps": {"project_id": project.ID}, "list_databases": {}, "search": {"query": "mcp-test"},
	} {
		got := rpc("tools/call", map[string]any{"name": name, "arguments": args})
		if got.IsError || len(got.Content) == 0 {
			t.Fatalf("%s failed", name)
		}
		if name == "get_project" && !strings.Contains(got.Content[0].Text, project.ID) {
			t.Fatal("wrong project")
		}
	}
	denied := rpc("tools/call", map[string]any{"name": "api_request", "arguments": map[string]string{"method": "GET", "path": "/api/auth/security"}})
	if !denied.IsError || len(denied.Content) == 0 || !strings.Contains(denied.Content[0].Text, "403") {
		t.Fatal("session-only endpoint should reject MCP tokens")
	}
}
