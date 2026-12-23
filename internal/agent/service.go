package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"app/internal/brand"
	"app/internal/executor"
	"app/internal/id"
	"app/internal/store"
)

// Operation is one in-flight or recently completed lifecycle action on an agent,
// surfaced in the panel's Queue menu and toast stack with live pull progress.
type Operation struct {
	ID         string     `json:"id"`
	AgentID    string     `json:"agent_id"`
	OrgID      string     `json:"org_id"`
	AgentName  string     `json:"agent_name"`
	Engine     string     `json:"engine"`
	Action     string     `json:"action"`
	Running    bool       `json:"running"`
	Step       string     `json:"step"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

var (
	ErrInvalid = errors.New("invalid agent settings")
	ErrBusy    = errors.New("the agent already has an operation in progress")
	agentName  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
)

type Host interface {
	executor.Executor
	executor.CommandExecutor
}

type Service struct {
	ctx  context.Context
	st   *store.Store
	ex   Host
	log  *slog.Logger
	mu   sync.Mutex
	busy map[string]bool
	ops  map[string]*Operation
	wg   sync.WaitGroup

	// ProxyBaseURL is the panel's internal LLM proxy prefix reachable from agent containers
	// (e.g. "http://dokyr:8080/api/agent-proxy"). When set, real LLM keys never enter containers.
	ProxyBaseURL string
	// HTTPClient is used by the LLM proxy to talk to upstream providers (optional).
	HTTPClient *http.Client
	// UpstreamOverride lets tests redirect upstream LLM traffic to a local httptest server.
	UpstreamOverride func(provider string) string
	// PublicURL returns the panel's public HTTPS origin (e.g. "https://panel.wasel.ma")
	// used to build each agent's fixed OAuth callback URL.
	PublicURL func(context.Context) string
	// OAuthTargetOverride lets tests redirect OAuth callbacks to a local httptest server.
	OAuthTargetOverride func(agentID string) string
}

func New(ctx context.Context, st *store.Store, ex Host, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{ctx: ctx, st: st, ex: ex, log: log, busy: map[string]bool{}, ops: map[string]*Operation{}}
}

func (s *Service) startOp(a store.AgentInstance, action, step string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	opID := id.New()
	s.ops[opID] = &Operation{
		ID:        opID,
		AgentID:   a.ID,
		OrgID:     a.OrgID,
		AgentName: a.Name,
		Engine:    a.Engine,
		Action:    action,
		Running:   true,
		Step:      step,
		StartedAt: time.Now().UTC(),
	}
	store.PanelChanges.Notify("agents")
	return opID
}

func (s *Service) setStep(opID, step string) {
	if opID == "" {
		return
	}
	s.mu.Lock()
	if op := s.ops[opID]; op != nil {
		op.Step = step
	}
	s.mu.Unlock()
	store.PanelChanges.Notify("agents")
}

func (s *Service) finishOp(opID, errMsg string) {
	if opID == "" {
		return
	}
	now := time.Now().UTC()
	s.mu.Lock()
	if op := s.ops[opID]; op != nil {
		op.Running = false
		op.Error = errMsg
		op.FinishedAt = &now
		if errMsg == "" {
			op.Step = ""
		}
	}
	// Prune old finished operations (> 2 minutes) to keep memory bounded.
	cutoff := now.Add(-2 * time.Minute)
	for k, op := range s.ops {
		if !op.Running && op.FinishedAt != nil && op.FinishedAt.Before(cutoff) {
			delete(s.ops, k)
		}
	}
	s.mu.Unlock()
	store.PanelChanges.Notify("agents")
}

// Operations returns all running and recently finished operations for orgID (or all if orgID == "").
func (s *Service) Operations(orgID string) []Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Operation{}
	for _, op := range s.ops {
		if orgID != "" && op.OrgID != orgID {
			continue
		}
		cp := *op
		out = append(out, cp)
	}
	slices.SortFunc(out, func(a, b Operation) int {
		if a.StartedAt.Before(b.StartedAt) {
			return -1
		}
		if a.StartedAt.After(b.StartedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Recover resumes any agent left in provisioning or stopping across a panel restart.
func (s *Service) Recover(ctx context.Context) error {
	list, err := s.st.ListAgentInstances(ctx)
	if err != nil {
		return err
	}
	for _, a := range list {
		if a.Status == "provisioning" && a.DesiredState == "running" {
			if s.acquire(a.ID) {
				opID := s.startOp(a, "create", "Resuming provisioning…")
				aid := a.ID
				s.wg.Add(1)
				go func() {
					defer s.wg.Done()
					defer s.release(aid)
					s.provision(aid, opID)
				}()
			}
		} else if a.Status == "stopping" {
			if s.acquire(a.ID) {
				opID := s.startOp(a, "stop", "Stopping container…")
				aid := a.ID
				s.wg.Add(1)
				go func() {
					defer s.wg.Done()
					defer s.release(aid)
					s.stop(aid, opID)
				}()
			}
		}
	}
	return nil
}

func ContainerName(id string) string { return brand.Slug + "-agent-" + strings.ToLower(id) }
func VolumeName(id string) string    { return ContainerName(id) + "-data" }

func Validate(in store.AgentInstance, secrets map[string]string, requireSecrets bool) error {
	if !agentName.MatchString(in.Name) {
		return fmt.Errorf("%w: name must start with a letter and contain up to 48 lowercase letters, digits or hyphens", ErrInvalid)
	}
	if math.IsNaN(in.CPULimit) || math.IsInf(in.CPULimit, 0) || in.CPULimit < 0 || in.CPULimit > 1024 ||
		in.MemoryMB < 0 || in.MemoryMB > 1048576 || (in.MemoryMB > 0 && in.MemoryMB < 256) {
		return fmt.Errorf("%w: CPU must be 0–1024 cores; memory must be 0 (unlimited) or 256–1048576 MiB", ErrInvalid)
	}
	if math.IsNaN(in.Config.DailyBudgetUSD) || math.IsInf(in.Config.DailyBudgetUSD, 0) || in.Config.DailyBudgetUSD < 0 ||
		math.IsNaN(in.Config.MonthlyBudgetUSD) || math.IsInf(in.Config.MonthlyBudgetUSD, 0) || in.Config.MonthlyBudgetUSD < 0 {
		return fmt.Errorf("%w: daily and monthly budgets must be 0 (unlimited) or positive", ErrInvalid)
	}
	if _, err := engineDriver(in.Engine, in.Version); err != nil {
		return err
	}
	validProviders := []string{"openrouter", "anthropic", "openai", "gemini", "custom"}
	if in.Config.Provider == "" {
		in.Config.Provider = "openrouter"
	}
	if !slices.Contains(validProviders, in.Config.Provider) {
		return fmt.Errorf("%w: unsupported provider %q", ErrInvalid, in.Config.Provider)
	}
	if in.Config.Provider == "custom" && strings.TrimSpace(in.Config.BaseURL) == "" {
		return fmt.Errorf("%w: custom provider requires a base URL", ErrInvalid)
	}
	if requireSecrets && strings.TrimSpace(secrets["api_key"]) == "" {
		return fmt.Errorf("%w: an LLM API key is required", ErrInvalid)
	}
	if in.Config.TelegramEnabled && requireSecrets && strings.TrimSpace(secrets["telegram_bot_token"]) == "" {
		return fmt.Errorf("%w: a Telegram bot token is required when Telegram is enabled", ErrInvalid)
	}
	if in.Config.DiscordEnabled && requireSecrets && strings.TrimSpace(secrets["discord_bot_token"]) == "" {
		return fmt.Errorf("%w: a Discord bot token is required when Discord is enabled", ErrInvalid)
	}
	if in.Config.SlackEnabled && requireSecrets && (strings.TrimSpace(secrets["slack_bot_token"]) == "" || strings.TrimSpace(secrets["slack_app_token"]) == "") {
		return fmt.Errorf("%w: Slack bot and app tokens are required when Slack is enabled", ErrInvalid)
	}
	return nil
}

func (s *Service) acquire(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[id] {
		return false
	}
	s.busy[id] = true
	return true
}

func (s *Service) release(id string) {
	s.mu.Lock()
	delete(s.busy, id)
	s.mu.Unlock()
}

// Wait blocks until all background provisioning/lifecycle tasks finish.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) Create(ctx context.Context, in store.AgentInstance, secrets map[string]string) (store.AgentInstance, error) {
	if in.Config.Provider == "" {
		in.Config.Provider = "openrouter"
	}
	if in.Version == "" {
		in.Version = "latest"
	}
	if err := Validate(in, secrets, true); err != nil {
		return store.AgentInstance{}, err
	}
	savedSecrets := map[string]string{}
	for k, v := range secrets {
		savedSecrets[k] = v
	}
	if strings.TrimSpace(savedSecrets["proxy_token"]) == "" {
		tok, err := generateProxyToken()
		if err != nil {
			return store.AgentInstance{}, err
		}
		savedSecrets["proxy_token"] = tok
	}
	if in.OAuthToken == "" {
		tok, err := generateOAuthToken()
		if err != nil {
			return store.AgentInstance{}, err
		}
		in.OAuthToken = tok
	}
	a, err := s.st.CreateAgentInstance(ctx, in, savedSecrets)
	if err != nil {
		return store.AgentInstance{}, err
	}
	if !s.acquire(a.ID) {
		return a, nil
	}
	opID := s.startOp(a, "create", "Preparing agent…")
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.release(a.ID)
		s.provision(a.ID, opID)
	}()
	return a, nil
}

func (s *Service) UpdateConfig(ctx context.Context, id string, cfg store.AgentConfig, secretUpdates map[string]string, cpu float64, memoryMB int64) (store.AgentInstance, error) {
	if !s.acquire(id) {
		return store.AgentInstance{}, ErrBusy
	}
	a, err := s.st.GetAgentInstance(ctx, id)
	if err != nil {
		s.release(id)
		return store.AgentInstance{}, err
	}
	existingSecrets, err := s.st.AgentInstanceSecrets(ctx, id)
	if err != nil {
		s.release(id)
		return store.AgentInstance{}, err
	}
	merged := map[string]string{}
	for k, v := range existingSecrets {
		merged[k] = v
	}
	for k, v := range secretUpdates {
		if k == "proxy_token" {
			continue // server-owned
		}
		if strings.TrimSpace(v) != "" {
			merged[k] = strings.TrimSpace(v)
		}
	}
	if strings.TrimSpace(merged["proxy_token"]) == "" {
		if tok, err := generateProxyToken(); err == nil {
			merged["proxy_token"] = tok
		}
	}
	if cfg.Provider == "" {
		cfg.Provider = "openrouter"
	}
	candidate := a
	candidate.Config = cfg
	candidate.CPULimit = cpu
	candidate.MemoryMB = memoryMB
	if err := Validate(candidate, merged, true); err != nil {
		s.release(id)
		return store.AgentInstance{}, err
	}
	updated, err := s.st.UpdateAgentInstance(ctx, id, cfg, merged, cpu, memoryMB)
	if err != nil {
		s.release(id)
		return store.AgentInstance{}, err
	}
	if updated.DesiredState == "running" {
		_ = s.st.SetAgentInstanceState(s.ctx, id, "running", "provisioning", "")
		updated.Status = "provisioning"
		opID := s.startOp(updated, "update", "Applying configuration…")
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer s.release(id)
			s.provision(id, opID)
		}()
	} else {
		s.release(id)
	}
	return updated, nil
}

func (s *Service) Action(ctx context.Context, id, action string) (store.AgentInstance, error) {
	if action != "start" && action != "stop" && action != "restart" {
		return store.AgentInstance{}, fmt.Errorf("%w: choose start, stop or restart", ErrInvalid)
	}
	if !s.acquire(id) {
		return store.AgentInstance{}, ErrBusy
	}
	a, err := s.st.GetAgentInstance(ctx, id)
	if err != nil {
		s.release(id)
		return store.AgentInstance{}, err
	}
	switch action {
	case "stop":
		_ = s.st.SetAgentInstanceState(ctx, id, "stopped", "stopping", "")
		a.DesiredState, a.Status = "stopped", "stopping"
	default:
		_ = s.st.SetAgentInstanceState(ctx, id, "running", "provisioning", "")
		a.DesiredState, a.Status = "running", "provisioning"
	}
	step := "Starting container…"
	if action == "stop" {
		step = "Stopping container…"
	} else if action == "restart" {
		step = "Restarting agent…"
	}
	opID := s.startOp(a, action, step)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.release(id)
		switch action {
		case "start":
			s.start(id, opID)
		case "stop":
			s.stop(id, opID)
		case "restart":
			s.provision(id, opID)
		}
	}()
	return a, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if !s.acquire(id) {
		return ErrBusy
	}
	defer s.release(id)
	if _, err := s.st.GetAgentInstance(ctx, id); err != nil {
		return err
	}
	_ = s.ex.StopContainer(ctx, ContainerName(id), 10*time.Second)
	_ = s.ex.RemoveContainer(ctx, ContainerName(id), true)
	return s.st.DeleteAgentInstance(ctx, id)
}

func (s *Service) provision(id, opID string) {
	ctx := s.ctx
	a, err := s.st.GetAgentInstance(ctx, id)
	if err != nil {
		s.finishOp(opID, "agent not found")
		return
	}
	secrets, err := s.st.AgentInstanceSecrets(ctx, id)
	if err != nil {
		msg := "could not read agent secrets"
		_ = s.st.SetAgentInstanceState(ctx, id, a.DesiredState, "failed", msg)
		s.finishOp(opID, msg)
		return
	}
	drv, err := engineDriver(a.Engine, a.Version)
	if err != nil {
		_ = s.st.SetAgentInstanceState(ctx, id, a.DesiredState, "failed", err.Error())
		s.finishOp(opID, err.Error())
		return
	}
	s.setStep(opID, "Ensuring network…")
	if err := s.ex.EnsureNetwork(ctx); err != nil {
		s.fail(id, opID, a.DesiredState, "network setup failed", err)
		return
	}
	spec := drv.Spec(a, secrets, s.ProxyBaseURL)
	spec.Name = ContainerName(a.ID)
	spec.Kind = executor.KindAgent
	spec.ResourceID = a.ID
	spec.CPUs = a.CPULimit
	spec.MemoryMB = a.MemoryMB
	spec.Restart = executor.RestartUnlessStopped
	if spec.Env == nil {
		spec.Env = map[string]string{}
	}
	if cb := s.OAuthCallbackURL(ctx, a); cb != "" {
		spec.Env["DOKYR_OAUTH_CALLBACK_URL"] = cb
		spec.Env["DOKYR_OAUTH_CALLBACK_PORT"] = fmt.Sprintf("%d", OAuthCallbackPort)
	}

	s.setStep(opID, "Pulling "+spec.Image+"…")
	layers := map[string]executor.PullProgress{}
	lastUpdate := time.Time{}
	if err := s.ex.PullImage(ctx, spec.Image, nil, func(p executor.PullProgress) {
		if p.Layer != "" {
			layers[p.Layer] = p
		}
		if time.Since(lastUpdate) < 300*time.Millisecond {
			return
		}
		lastUpdate = time.Now()
		var cur, tot int64
		var extracting int
		for _, lp := range layers {
			if lp.Total > 0 {
				cur += lp.Current
				tot += lp.Total
			}
			if strings.Contains(strings.ToLower(lp.Status), "extract") {
				extracting++
			}
		}
		if tot > 0 {
			pct := min(100, int((cur*100)/tot))
			s.setStep(opID, fmt.Sprintf("Pulling %s… %d%% (%s / %s)", spec.Image, pct, formatMiB(cur), formatMiB(tot)))
		} else if extracting > 0 {
			s.setStep(opID, fmt.Sprintf("Extracting %s…", spec.Image))
		} else if p.Status != "" {
			s.setStep(opID, fmt.Sprintf("Pulling %s: %s", spec.Image, p.Status))
		}
	}); err != nil {
		s.fail(id, opID, a.DesiredState, "failed to pull image "+spec.Image, err)
		return
	}

	s.setStep(opID, "Creating container…")
	_ = s.ex.StopContainer(ctx, spec.Name, 10*time.Second)
	_ = s.ex.RemoveContainer(ctx, spec.Name, true)

	cid, err := s.ex.CreateContainer(ctx, spec)
	if err != nil {
		s.fail(id, opID, a.DesiredState, "failed to create agent container", err)
		return
	}
	s.setStep(opID, "Starting container…")
	if err := s.ex.StartContainer(ctx, cid); err != nil {
		s.fail(id, opID, a.DesiredState, "failed to start agent container", err)
		return
	}
	s.setStep(opID, "Writing configuration…")
	if err := drv.SyncFiles(ctx, s.ex, cid, a, secrets, s.ProxyBaseURL); err != nil {
		s.log.Warn("agent config sync", "agent", a.Name, "error", err)
	} else {
		// Restart once so the agent's entrypoint/supervision boots with the freshly synced
		// /opt/data/config.yaml and /opt/data/.env from the very start.
		s.setStep(opID, "Reloading agent with configuration…")
		_ = s.ex.StopContainer(ctx, cid, 10*time.Second)
		if err := s.ex.StartContainer(ctx, cid); err != nil {
			s.fail(id, opID, a.DesiredState, "failed to reload agent container", err)
			return
		}
	}
	_ = s.st.SetAgentInstanceState(ctx, id, "running", "running", "")
	s.finishOp(opID, "")
}

func formatMiB(b int64) string {
	const mib = 1024 * 1024
	const gib = 1024 * mib
	if b >= gib {
		return fmt.Sprintf("%.1f GiB", float64(b)/float64(gib))
	}
	return fmt.Sprintf("%d MiB", b/mib)
}

func (s *Service) start(id, opID string) {
	ctx := s.ctx
	name := ContainerName(id)
	if _, err := s.ex.InspectContainer(ctx, name); errors.Is(err, executor.ErrNotFound) {
		s.provision(id, opID)
		return
	}
	s.setStep(opID, "Starting container…")
	if err := s.ex.StartContainer(ctx, name); err != nil {
		s.fail(id, opID, "running", "failed to start agent container", err)
		return
	}
	_ = s.st.SetAgentInstanceState(ctx, id, "running", "running", "")
	s.finishOp(opID, "")
}

func (s *Service) stop(id, opID string) {
	ctx := s.ctx
	name := ContainerName(id)
	s.setStep(opID, "Stopping container…")
	if err := s.ex.StopContainer(ctx, name, 10*time.Second); err != nil && !errors.Is(err, executor.ErrNotFound) {
		s.fail(id, opID, "stopped", "failed to stop agent container", err)
		return
	}
	_ = s.st.SetAgentInstanceState(ctx, id, "stopped", "stopped", "")
	s.finishOp(opID, "")
}

func (s *Service) fail(id, opID, desired, msg string, err error) {
	s.log.Error("agent operation", "agent", id, "msg", msg, "error", err)
	_ = s.st.SetAgentInstanceState(s.ctx, id, desired, "failed", msg)
	s.finishOp(opID, msg)
}

func (s *Service) Runtime(ctx context.Context, id string) string {
	c, err := s.ex.InspectContainer(ctx, ContainerName(id))
	if errors.Is(err, executor.ErrNotFound) {
		return "missing"
	}
	if err != nil {
		return "unavailable"
	}
	if c.Running {
		return "running"
	}
	if c.State != "" {
		return c.State
	}
	return "stopped"
}

func (s *Service) Logs(ctx context.Context, id string) ([]executor.LogLine, error) {
	var lines []executor.LogLine
	err := s.ex.Logs(ctx, ContainerName(id), executor.LogOptions{Tail: 300}, func(l executor.LogLine) {
		lines = append(lines, l)
	})
	if errors.Is(err, executor.ErrNotFound) {
		return []executor.LogLine{}, nil
	}
	return lines, err
}

func (s *Service) OpenTerminal(ctx context.Context, id, shell string, cols, rows uint) (executor.Terminal, error) {
	te, ok := s.ex.(executor.TerminalExecutor)
	if !ok {
		return nil, errors.New("terminal is unavailable")
	}
	return te.OpenTerminal(ctx, ContainerName(id), shell, cols, rows)
}
