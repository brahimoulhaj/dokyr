package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"panel/internal/executor/executortest"
	"panel/internal/store"
)

func TestProxyHidesRealKeyTracksUsageAndEnforcesBudget(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	host := &fakeHost{Fake: executortest.New()}
	svc := New(ctx, st, host, nil)
	svc.ProxyBaseURL = "http://dokyr:8080/api/agent-proxy"

	// Fake upstream OpenRouter server: verifies real key arrives and returns usage + cost.
	var seenAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"anthropic/claude-sonnet-4","usage":{"prompt_tokens":1000,"completion_tokens":500,"total_tokens":1500,"cost":0.75}}`))
	}))
	defer upstream.Close()
	svc.UpstreamOverride = func(string) string { return upstream.URL }

	a, err := svc.Create(ctx, store.AgentInstance{
		Name:     "hermes-budget",
		Engine:   "hermes",
		Version:  "latest",
		CPULimit: 1,
		MemoryMB: 1024,
		Config: store.AgentConfig{
			Provider:       "openrouter",
			Model:          "anthropic/claude-sonnet-4",
			DailyBudgetUSD: 0.50,
			StopOnBudget:   true,
		},
	}, map[string]string{
		"api_key": "sk-or-REAL-SECRET-KEY",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.Wait()

	// 1. Verify the real API key NEVER entered the container env.
	spec := host.Specs[0]
	if spec.Env["OPENROUTER_API_KEY"] == "sk-or-REAL-SECRET-KEY" {
		t.Fatal("real API key leaked into container env!")
	}
	proxyTok := spec.Env["OPENROUTER_API_KEY"]
	if !strings.HasPrefix(proxyTok, "dkr_ag_") {
		t.Fatalf("expected proxy token in container env, got %q", proxyTok)
	}
	if spec.Env["OPENROUTER_BASE_URL"] != "http://dokyr:8080/api/agent-proxy/"+a.ID+"/v1" {
		t.Fatalf("unexpected proxy base url: %q", spec.Env["OPENROUTER_BASE_URL"])
	}

	// 2. Wrong token is rejected with 401.
	badReq := httptest.NewRequest(http.MethodPost, "/api/agent-proxy/"+a.ID+"/v1/chat/completions", strings.NewReader(`{}`))
	badReq.Header.Set("Authorization", "Bearer wrong-token")
	badRec := httptest.NewRecorder()
	svc.ServeProxy(badRec, badReq, a.ID, "v1/chat/completions")
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", badRec.Code)
	}

	// 3. Valid request succeeds, injects real key upstream, and records $0.75 usage.
	req := httptest.NewRequest(http.MethodPost, "/api/agent-proxy/"+a.ID+"/v1/chat/completions", strings.NewReader(`{"model":"anthropic/claude-sonnet-4"}`))
	req.Header.Set("Authorization", "Bearer "+proxyTok)
	rec := httptest.NewRecorder()
	svc.ServeProxy(rec, req, a.ID, "v1/chat/completions")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if seenAuth != "Bearer sk-or-REAL-SECRET-KEY" {
		t.Fatalf("expected upstream to receive real key, got %q", seenAuth)
	}

	// 4. Second request exceeds $0.50 daily budget -> 429 + auto-stops container!
	req2 := httptest.NewRequest(http.MethodPost, "/api/agent-proxy/"+a.ID+"/v1/chat/completions", strings.NewReader(`{"model":"anthropic/claude-sonnet-4"}`))
	req2.Header.Set("Authorization", "Bearer "+proxyTok)
	rec2 := httptest.NewRecorder()
	svc.ServeProxy(rec2, req2, a.ID, "v1/chat/completions")
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on budget breach, got %d: %s", rec2.Code, rec2.Body.String())
	}
	// Give the auto-stop goroutine a moment to acquire & finish.
	time.Sleep(50 * time.Millisecond)
	svc.Wait()
	if svc.Runtime(ctx, a.ID) == "running" {
		t.Fatal("expected container to be auto-stopped when budget was exceeded")
	}

	// 5. Usage summary reflects 1500 tokens, $0.75 spend, and 1 blocked request.
	summary, err := st.AgentUsageSummary(ctx, a.ID, "24h", time.Now().UTC().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("usage summary: %v", err)
	}
	if summary.TotalTokens != 1500 || summary.CostUSD < 0.74 || summary.BlockedRequests != 1 {
		t.Fatalf("unexpected usage summary: %+v", summary)
	}
}
