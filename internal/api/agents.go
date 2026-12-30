package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"panel/internal/agent"
	"panel/internal/executor"
	"panel/internal/store"
)

func (s *Server) SetAgents(a *agent.Service) { s.agents = a }

type agentJSON struct {
	store.AgentInstance
	Host              string          `json:"host"`
	Volume            string          `json:"volume"`
	Runtime           string          `json:"runtime"`
	OAuthCallbackURL  string          `json:"oauth_callback_url,omitempty"`
	OAuthCallbackPort int             `json:"oauth_callback_port"`
	ConfiguredSecrets map[string]bool `json:"configured_secrets"`
}

func (s *Server) agentJSON(ctx context.Context, a store.AgentInstance) agentJSON {
	runtime := "unavailable"
	oauthURL := ""
	if s.agents != nil {
		runtime = s.agents.Runtime(ctx, a.ID)
		oauthURL = s.agents.OAuthCallbackURL(ctx, a)
	}
	configured := map[string]bool{}
	if sec, err := s.store.AgentInstanceSecrets(ctx, a.ID); err == nil {
		for k, v := range sec {
			if strings.TrimSpace(v) != "" {
				configured[k] = true
			}
		}
	}
	return agentJSON{
		AgentInstance:     a,
		Host:              agent.ContainerName(a.ID),
		Volume:            agent.VolumeName(a.ID),
		Runtime:           runtime,
		OAuthCallbackURL:  oauthURL,
		OAuthCallbackPort: agent.OAuthCallbackPort,
		ConfiguredSecrets: configured,
	}
}

func (s *Server) requireAgents(w http.ResponseWriter) bool {
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "agent management is unavailable")
		return false
	}
	return true
}

func (s *Server) agentError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, agent.ErrInvalid) {
		invalid(w, err.Error())
		return true
	}
	if errors.Is(err, agent.ErrBusy) {
		writeError(w, http.StatusConflict, "busy", err.Error())
		return true
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
		return s.storeError(w, "agent", err, "an agent with this name already exists")
	}
	s.log.Error("agent operation", "error", err)
	writeError(w, http.StatusBadGateway, "agent_failed", "the agent operation failed; check Docker and try again")
	return true
}

func (s *Server) handleAgentEngines(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, agent.Engines())
}

func (s *Server) handleAgentOperations(w http.ResponseWriter, r *http.Request) {
	if s.agents == nil {
		writeJSON(w, http.StatusOK, []agent.Operation{})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.agents.Operations(store.OrgFrom(r.Context())))
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAgentInstances(r.Context())
	if s.storeError(w, "list agents", err, "") {
		return
	}
	out := make([]agentJSON, 0, len(list))
	for _, a := range list {
		out = append(out, agentFor(userFrom(r.Context()), s.agentJSON(r.Context(), a)))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAgentInstance(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get agent", err, "") {
		return
	}
	writeJSON(w, http.StatusOK, agentFor(userFrom(r.Context()), s.agentJSON(r.Context(), a)))
}

func (s *Server) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	var in struct {
		Name     string            `json:"name"`
		Engine   string            `json:"engine"`
		Version  string            `json:"version"`
		CPULimit float64           `json:"cpu_limit"`
		MemoryMB int64             `json:"memory_mb"`
		Config   store.AgentConfig `json:"config"`
		Secrets  map[string]string `json:"secrets"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.agents.Create(r.Context(), store.AgentInstance{
		Name:     in.Name,
		Engine:   in.Engine,
		Version:  in.Version,
		CPULimit: in.CPULimit,
		MemoryMB: in.MemoryMB,
		Config:   in.Config,
	}, in.Secrets)
	if s.agentError(w, err) {
		return
	}
	s.audit(r, "agent.create", "agent", a.ID, a.Name, a.Engine+":"+a.Version)
	writeJSON(w, http.StatusAccepted, s.agentJSON(r.Context(), a))
}

func (s *Server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	var in struct {
		CPULimit float64           `json:"cpu_limit"`
		MemoryMB int64             `json:"memory_mb"`
		Config   store.AgentConfig `json:"config"`
		Secrets  map[string]string `json:"secrets"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.agents.UpdateConfig(r.Context(), r.PathValue("id"), in.Config, in.Secrets, in.CPULimit, in.MemoryMB)
	if s.agentError(w, err) {
		return
	}
	s.audit(r, "agent.update", "agent", a.ID, a.Name, "")
	writeJSON(w, http.StatusOK, s.agentJSON(r.Context(), a))
}

func (s *Server) handleAgentAction(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	id, action := r.PathValue("id"), r.PathValue("action")
	a, err := s.agents.Action(r.Context(), id, action)
	if s.agentError(w, err) {
		return
	}
	s.audit(r, "agent."+action, "agent", a.ID, a.Name, "")
	writeJSON(w, http.StatusAccepted, s.agentJSON(r.Context(), a))
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	a, err := s.store.GetAgentInstance(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get agent", err, "") {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name != a.Name {
		invalid(w, "confirm deletion with the agent name")
		return
	}
	if err := s.agents.Delete(r.Context(), a.ID); s.agentError(w, err) {
		return
	}
	s.audit(r, "agent.delete", "agent", a.ID, a.Name, "Data volume retained: "+agent.VolumeName(a.ID))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAgentLogs(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	if _, err := s.store.GetAgentInstance(r.Context(), r.PathValue("id")); s.storeError(w, "get agent", err, "") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	lines, err := s.agents.Logs(ctx, r.PathValue("id"))
	if s.agentError(w, err) {
		return
	}
	out := make([]logEvent, 0, len(lines))
	for _, l := range lines {
		out = append(out, logEvent{Stream: l.Stream, Text: l.Text, Time: l.Time.UTC().Format(time.RFC3339Nano)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAgentTerminal(w http.ResponseWriter, r *http.Request) {
	if !terminalOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-origin terminal blocked")
		return
	}
	if !s.requireAgents(w) {
		return
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	shell := r.URL.Query().Get("shell")
	if !terminalSize(cols, rows) || !executor.ValidShell(shell) {
		invalid(w, "choose a supported shell and valid terminal dimensions")
		return
	}
	a, err := s.store.GetAgentInstance(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get terminal agent", err, "") {
		return
	}
	s.serveTerminal(w, r, terminalSession{
		open: func(ctx context.Context) (executor.Terminal, error) {
			return s.agents.OpenTerminal(ctx, a.ID, shell, uint(cols), uint(rows))
		},
		failed: "Cannot open shell. Check the agent container is running and the selected shell is installed.",
		audit:  func(action string) { s.audit(r, "agent.terminal."+action, "agent", a.ID, a.Name, shell) },
	})
}

func (s *Server) handleAgentUsage(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAgentInstance(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get agent", err, "") {
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "7d"
	}
	var window time.Duration
	switch rng {
	case "24h":
		window = 24 * time.Hour
	case "7d":
		window = 7 * 24 * time.Hour
	case "30d":
		window = 30 * 24 * time.Hour
	default:
		invalid(w, "range must be one of 24h, 7d, 30d")
		return
	}
	summary, err := s.store.AgentUsageSummary(r.Context(), a.ID, rng, time.Now().UTC().Add(-window))
	if s.storeError(w, "agent usage", err, "") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, summary)
}

// handleAgentProxy is called directly by managed agent containers using their per-agent
// proxy_token (outside session auth). It enforces budgets, injects the real decrypted
// LLM API key, streams responses, and records token/cost usage.
func (s *Server) handleAgentProxy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	s.agents.ServeProxy(w, r, r.PathValue("id"), r.PathValue("path"))
}

// handleAgentOAuthCallback is a public, tokenized HTTPS callback endpoint so remote browsers
// (phone, Telegram, Teams) can complete OAuth redirects to an agent without a Dokyr session.
func (s *Server) handleAgentOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgents(w) {
		return
	}
	s.agents.ServeOAuthCallback(w, r, r.PathValue("token"))
}
