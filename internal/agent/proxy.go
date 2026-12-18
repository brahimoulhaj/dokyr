package agent

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"panel/internal/store"
)

func generateProxyToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "dkr_ag_" + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// ProxyModelBaseURL returns the provider-appropriate base URL for an agent's LLM proxy.
func ProxyModelBaseURL(proxyBaseURL, agentID, provider string) string {
	base := strings.TrimRight(strings.TrimSpace(proxyBaseURL), "/")
	if base == "" {
		return ""
	}
	agentBase := base + "/" + agentID
	switch provider {
	case "anthropic":
		return agentBase
	case "gemini":
		return agentBase + "/v1beta"
	default: // openrouter, openai, custom
		return agentBase + "/v1"
	}
}

// ProxyEnv returns provider API key and base URL environment variables for ANY agent engine
// (Hermes, OpenClaw, etc.). When proxyBaseURL and a proxy_token are available, the container
// receives only the per-agent proxy token and routes through Dokyr — the real LLM API key
// never enters the container.
func ProxyEnv(proxyBaseURL string, a store.AgentInstance, secrets map[string]string) map[string]string {
	env := map[string]string{}
	base := strings.TrimRight(strings.TrimSpace(proxyBaseURL), "/")
	proxyTok := strings.TrimSpace(secrets["proxy_token"])
	realKey := strings.TrimSpace(secrets["api_key"])

	if base != "" && proxyTok != "" {
		modelBase := ProxyModelBaseURL(base, a.ID, a.Config.Provider)
		switch a.Config.Provider {
		case "anthropic":
			env["ANTHROPIC_API_KEY"] = proxyTok
			env["ANTHROPIC_BASE_URL"] = modelBase
		case "openai":
			env["OPENAI_API_KEY"] = proxyTok
			env["OPENAI_BASE_URL"] = modelBase
		case "gemini":
			env["GEMINI_API_KEY"] = proxyTok
			env["GOOGLE_API_KEY"] = proxyTok
			env["GEMINI_BASE_URL"] = modelBase
			env["GOOGLE_GEMINI_BASE_URL"] = modelBase
			env["GEMINI_API_BASE"] = modelBase
		case "custom":
			env["OPENAI_API_KEY"] = proxyTok
			env["OPENAI_BASE_URL"] = modelBase
		default: // openrouter
			env["OPENROUTER_API_KEY"] = proxyTok
			env["OPENROUTER_BASE_URL"] = modelBase
			env["OPENAI_BASE_URL"] = modelBase
		}
		return env
	}

	// Fallback when no internal proxy URL is configured.
	if realKey != "" {
		switch a.Config.Provider {
		case "anthropic":
			env["ANTHROPIC_API_KEY"] = realKey
		case "openai", "custom":
			env["OPENAI_API_KEY"] = realKey
		case "gemini":
			env["GEMINI_API_KEY"] = realKey
		default:
			env["OPENROUTER_API_KEY"] = realKey
		}
	}
	if a.Config.Provider == "custom" && strings.TrimSpace(a.Config.BaseURL) != "" {
		env["OPENAI_BASE_URL"] = strings.TrimSpace(a.Config.BaseURL)
	}
	return env
}

func upstreamBase(cfg store.AgentConfig) (string, error) {
	switch cfg.Provider {
	case "openrouter", "":
		return "https://openrouter.ai/api", nil
	case "openai":
		return "https://api.openai.com", nil
	case "anthropic":
		return "https://api.anthropic.com", nil
	case "gemini":
		return "https://generativelanguage.googleapis.com", nil
	case "custom":
		u := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		if u == "" {
			return "", errors.New("custom provider base URL is empty")
		}
		// If the user entered ".../v1" and the client requests "/v1/chat/completions", avoid "/v1/v1".
		return strings.TrimSuffix(u, "/v1"), nil
	default:
		return "", errors.New("unsupported provider")
	}
}

func extractRequestToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if k := strings.TrimSpace(r.Header.Get("x-api-key")); k != "" {
		return k
	}
	if k := strings.TrimSpace(r.Header.Get("x-goog-api-key")); k != "" {
		return k
	}
	return strings.TrimSpace(r.URL.Query().Get("key"))
}

// ServeProxy forwards an LLM API request from a managed agent to its configured upstream
// provider, enforces daily/monthly budgets (optionally stopping the container on breach),
// and records token & cost usage in SQLite.
func (s *Service) ServeProxy(w http.ResponseWriter, r *http.Request, agentID, subpath string) {
	start := time.Now()
	a, err := s.st.GetAgentInstance(r.Context(), agentID)
	if err != nil {
		writeProxyError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	secrets, err := s.st.AgentInstanceSecrets(r.Context(), agentID)
	if err != nil {
		writeProxyError(w, http.StatusInternalServerError, "internal", "could not read agent credentials")
		return
	}
	wantTok := strings.TrimSpace(secrets["proxy_token"])
	gotTok := extractRequestToken(r)
	if wantTok == "" || subtle.ConstantTimeCompare([]byte(wantTok), []byte(gotTok)) != 1 {
		writeProxyError(w, http.StatusUnauthorized, "unauthorized", "invalid agent proxy token")
		return
	}

	// Enforce daily & monthly budgets before calling upstream.
	if reason := s.checkBudget(r, a); reason != "" {
		_ = s.st.RecordAgentUsage(s.ctx, store.AgentUsage{
			OrgID:    a.OrgID,
			AgentID:  a.ID,
			Provider: a.Config.Provider,
			Model:    a.Config.Model,
			Status:   http.StatusTooManyRequests,
		})
		if a.Config.StopOnBudget {
			go func() {
				if _, err := s.Action(s.ctx, a.ID, "stop"); err != nil {
					s.log.Warn("auto-stop on budget exceeded", "agent", a.Name, "error", err)
				}
			}()
		}
		writeProxyError(w, http.StatusTooManyRequests, "budget_exceeded", reason)
		return
	}

	base, err := upstreamBase(a.Config)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "bad_provider", err.Error())
		return
	}
	if s.UpstreamOverride != nil {
		if ov := s.UpstreamOverride(a.Config.Provider); ov != "" {
			base = strings.TrimRight(ov, "/")
		}
	}

	if !strings.HasPrefix(subpath, "/") {
		subpath = "/" + subpath
	}
	geminiOpenAI := false
	if a.Config.Provider == "gemini" {
		if strings.Contains(subpath, "/openai/") || strings.HasSuffix(subpath, "/chat/completions") || strings.HasSuffix(subpath, "/embeddings") {
			geminiOpenAI = true
			if !strings.Contains(subpath, "/openai/") {
				subpath = strings.TrimPrefix(subpath, "/v1beta")
				subpath = strings.TrimPrefix(subpath, "/v1")
				subpath = "/v1beta/openai" + subpath
			}
		}
	}
	targetURL, err := url.Parse(base + subpath)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "bad_url", "invalid upstream URL")
		return
	}
	q := r.URL.Query()
	q.Del("key")
	realKey := strings.TrimSpace(secrets["api_key"])
	if a.Config.Provider == "gemini" && !geminiOpenAI && realKey != "" {
		q.Set("key", realKey)
	}
	targetURL.RawQuery = q.Encode()

	// Peek request body (up to 64 KB for model name extraction) while forwarding full body.
	reqBody, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		writeProxyError(w, http.StatusBadRequest, "bad_request", "could not read request body")
		return
	}
	reqModel := a.Config.Model
	var reqMeta struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(reqBody, &reqMeta) == nil && reqMeta.Model != "" {
		reqModel = reqMeta.Model
	}
	isChatCompletions := strings.HasSuffix(subpath, "/chat/completions")
	if len(reqBody) > 0 && (geminiOpenAI || isChatCompletions) {
		var obj map[string]any
		if json.Unmarshal(reqBody, &obj) == nil {
			changed := false
			if geminiOpenAI && stripKeyRecursive(obj, "thinking_config") {
				changed = true
			}
			// OpenAI-compatible streaming endpoints (OpenAI, Gemini /openai, OpenRouter) omit
			// token usage unless stream_options.include_usage is true. Inject it transparently.
			if isChatCompletions {
				if stream, _ := obj["stream"].(bool); stream {
					opts, _ := obj["stream_options"].(map[string]any)
					if opts == nil {
						opts = map[string]any{}
					}
					if inc, _ := opts["include_usage"].(bool); !inc {
						opts["include_usage"] = true
						obj["stream_options"] = opts
						changed = true
					}
				}
			}
			if changed {
				if cleaned, err := json.Marshal(obj); err == nil {
					reqBody = cleaned
				}
			}
		}
	}

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL.String(), bytes.NewReader(reqBody))
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "bad_request", err.Error())
		return
	}
	copyHeaders(upReq.Header, r.Header)
	upReq.Header.Del("Authorization")
	upReq.Header.Del("x-api-key")
	upReq.Header.Del("x-goog-api-key")
	upReq.Header.Del("Host")
	upReq.Header.Del("Accept-Encoding") // let Go handle decompression transparently so SSE/JSON parsing never sees raw gzip bytes
	upReq.Header.Del("Content-Length")
	if realKey != "" {
		switch a.Config.Provider {
		case "anthropic":
			upReq.Header.Set("x-api-key", realKey)
		case "gemini":
			if geminiOpenAI {
				upReq.Header.Set("Authorization", "Bearer "+realKey)
			} else {
				upReq.Header.Set("x-goog-api-key", realKey)
			}
		default:
			upReq.Header.Set("Authorization", "Bearer "+realKey)
		}
	}

	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, err := client.Do(upReq)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "upstream_error", "upstream LLM request failed")
		return
	}
	defer resp.Body.Close()

	copyHeaders(w.Header(), resp.Header)
	w.Header().Del("Content-Encoding")
	w.Header().Del("Content-Length")
	w.WriteHeader(resp.StatusCode)

	isSSE := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
	var parsed parsedUsage
	parsed.model = reqModel

	if isSSE {
		streamAndParseSSE(w, resp.Body, &parsed)
	} else {
		var buf bytes.Buffer
		_, _ = io.Copy(io.MultiWriter(w, &limitedWriter{w: &buf, remain: 512 * 1024}), resp.Body)
		parseUsageJSON(buf.Bytes(), &parsed)
	}

	if parsed.total == 0 {
		parsed.total = parsed.input + parsed.output
	}
	cost := parsed.cost
	if cost == 0 && (parsed.input > 0 || parsed.output > 0) {
		cost = EstimateCost(parsed.model, parsed.input, parsed.cached, parsed.output)
	}
	if isChatCompletions {
		s.log.Info("agent llm usage", "agent", a.Name, "provider", a.Config.Provider, "model", parsed.model,
			"status", resp.StatusCode, "sse", isSSE, "in", parsed.input, "cached", parsed.cached, "out", parsed.output, "cost_usd", cost)
	}
	_ = s.st.RecordAgentUsage(s.ctx, store.AgentUsage{
		OrgID:        a.OrgID,
		AgentID:      a.ID,
		Provider:     a.Config.Provider,
		Model:        parsed.model,
		InputTokens:  parsed.input,
		CachedTokens: parsed.cached,
		OutputTokens: parsed.output,
		TotalTokens:  parsed.total,
		CostUSD:      cost,
		LatencyMs:    time.Since(start).Milliseconds(),
		Status:       resp.StatusCode,
	})
}

func (s *Service) checkBudget(r *http.Request, a store.AgentInstance) string {
	nowUTC := time.Now().UTC()
	if a.Config.DailyBudgetUSD > 0 {
		startOfDay := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
		if spent, err := s.st.AgentSpendSince(r.Context(), a.ID, startOfDay); err == nil && spent >= a.Config.DailyBudgetUSD {
			return "daily budget limit reached for this agent"
		}
	}
	if a.Config.MonthlyBudgetUSD > 0 {
		startOfMonth := time.Date(nowUTC.Year(), nowUTC.Month(), 1, 0, 0, 0, 0, time.UTC)
		if spent, err := s.st.AgentSpendSince(r.Context(), a.ID, startOfMonth); err == nil && spent >= a.Config.MonthlyBudgetUSD {
			return "monthly budget limit reached for this agent"
		}
	}
	return ""
}

type parsedUsage struct {
	model  string
	input  int64
	cached int64
	output int64
	total  int64
	cost   float64
}

func streamAndParseSSE(w http.ResponseWriter, body io.Reader, out *parsedUsage) {
	flusher, _ := w.(http.Flusher)
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		_, _ = w.Write(line)
		_, _ = w.Write([]byte("\n"))
		if flusher != nil {
			flusher.Flush()
		}
		if bytes.HasPrefix(line, []byte("data:")) {
			payload := bytes.TrimSpace(line[5:])
			if len(payload) > 0 && !bytes.Equal(payload, []byte("[DONE]")) {
				parseUsageJSON(payload, out)
			}
		}
	}
}

func parseUsageJSON(data []byte, out *parsedUsage) {
	var root struct {
		Model string `json:"model"`
		Usage *struct {
			PromptTokens         int64   `json:"prompt_tokens"`
			CompletionTokens     int64   `json:"completion_tokens"`
			TotalTokens          int64   `json:"total_tokens"`
			InputTokens          int64   `json:"input_tokens"`
			OutputTokens         int64   `json:"output_tokens"`
			CachedTokens         int64   `json:"cached_tokens"`
			CacheReadInputTokens int64   `json:"cache_read_input_tokens"`
			Cost                 float64 `json:"cost"`
			PromptTokensDetails  *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
		Message *struct {
			Model string `json:"model"`
			Usage *struct {
				InputTokens          int64 `json:"input_tokens"`
				OutputTokens         int64 `json:"output_tokens"`
				CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
		UsageMetadata *struct {
			PromptTokenCount        int64 `json:"promptTokenCount"`
			CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
			CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
			ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
			TotalTokenCount         int64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if json.Unmarshal(data, &root) != nil {
		return
	}
	if root.Model != "" {
		out.model = root.Model
	}
	if root.Usage != nil {
		if root.Usage.PromptTokens > 0 {
			out.input = root.Usage.PromptTokens
		}
		if root.Usage.InputTokens > 0 {
			out.input = root.Usage.InputTokens
		}
		if root.Usage.PromptTokensDetails != nil && root.Usage.PromptTokensDetails.CachedTokens > 0 {
			out.cached = root.Usage.PromptTokensDetails.CachedTokens
		} else if root.Usage.CachedTokens > 0 {
			out.cached = root.Usage.CachedTokens
		}
		// Anthropic reports cache_read_input_tokens separately from uncached input_tokens.
		if root.Usage.CacheReadInputTokens > 0 {
			out.cached = root.Usage.CacheReadInputTokens
			out.input += root.Usage.CacheReadInputTokens
		}
		if root.Usage.CompletionTokens > 0 {
			out.output = root.Usage.CompletionTokens
		}
		if root.Usage.OutputTokens > 0 {
			out.output = root.Usage.OutputTokens
		}
		if root.Usage.TotalTokens > 0 {
			out.total = root.Usage.TotalTokens
		}
		if root.Usage.Cost > 0 {
			out.cost = root.Usage.Cost
		}
	}
	if root.Message != nil {
		if root.Message.Model != "" {
			out.model = root.Message.Model
		}
		if root.Message.Usage != nil {
			if root.Message.Usage.InputTokens > 0 {
				out.input = root.Message.Usage.InputTokens
			}
			if root.Message.Usage.CacheReadInputTokens > 0 {
				out.cached = root.Message.Usage.CacheReadInputTokens
				out.input += root.Message.Usage.CacheReadInputTokens
			}
			if root.Message.Usage.OutputTokens > 0 {
				out.output = root.Message.Usage.OutputTokens
			}
		}
	}
	if root.UsageMetadata != nil {
		if root.UsageMetadata.PromptTokenCount > 0 {
			out.input = root.UsageMetadata.PromptTokenCount
		}
		if root.UsageMetadata.CachedContentTokenCount > 0 {
			out.cached = root.UsageMetadata.CachedContentTokenCount
		}
		if root.UsageMetadata.CandidatesTokenCount > 0 || root.UsageMetadata.ThoughtsTokenCount > 0 {
			out.output = root.UsageMetadata.CandidatesTokenCount + root.UsageMetadata.ThoughtsTokenCount
		}
		if root.UsageMetadata.TotalTokenCount > 0 {
			out.total = root.UsageMetadata.TotalTokenCount
		}
	}
}

type limitedWriter struct {
	w      *bytes.Buffer
	remain int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.remain > 0 {
		n := len(p)
		if n > l.remain {
			n = l.remain
		}
		_, _ = l.w.Write(p[:n])
		l.remain -= n
	}
	return len(p), nil
}

func copyHeaders(dst, src http.Header) {
	for k, vals := range src {
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func writeProxyError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    code,
			"code":    code,
		},
	})
}

func stripKeyRecursive(v any, key string) bool {
	removed := false
	switch t := v.(type) {
	case map[string]any:
		if _, ok := t[key]; ok {
			delete(t, key)
			removed = true
		}
		for _, child := range t {
			if stripKeyRecursive(child, key) {
				removed = true
			}
		}
	case []any:
		for _, item := range t {
			if stripKeyRecursive(item, key) {
				removed = true
			}
		}
	}
	return removed
}
