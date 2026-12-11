package feature_test

import (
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
