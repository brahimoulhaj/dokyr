package services

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"app/internal/account"
	"app/internal/brand"
	"app/internal/mcpapi"
	"app/internal/notify"
	"app/internal/store"
)

// MCPHandler wires the v0.44 tool API to the same runtime as the Laravel handlers.
// Its private mux is only reachable through bearer-authenticated MCP requests.
func (s *Services) MCPHandler(st *store.Store, publicURL string, limits store.BuildLimits) http.Handler {
	return s.PanelAPI(st, publicURL, limits).Handler()
}

// Panel is the API server the running panel shares, so its locks (a network migration's,
// for one) hold across requests. A test gets one on its own transaction.
func Panel(ctx context.Context) *mcpapi.Server {
	svc := From(ctx)
	if svc.SettingsAPI != nil {
		return svc.SettingsAPI
	}
	return svc.PanelAPI(Store(ctx), svc.MCPPublicURL, store.BuildLimits{Concurrent: 1})
}

func (s *Services) PanelAPI(st *store.Store, publicURL string, limits store.BuildLimits) *mcpapi.Server {
	server := mcpapi.New(st, account.New(st), slog.Default(), brand.Version)
	server.SetMultiTenant(s.MultiTenant)
	server.SetPowerDNS(s.PowerDNS)
	server.SetAuthPublicURL(publicURL)
	server.SetBuildDefaults(limits)
	server.SetDatabases(s.Databases)
	server.SetGitSources(s.GitSources)
	if s.Proxy != nil {
		server.SetProxy(s.Proxy)
	}
	if s.Deployer != nil {
		server.SetDeployer(s.Deployer)
	}
	if s.Registry != nil {
		server.SetRegistry(s.Registry)
	}
	if s.ObjectStore != nil {
		server.SetObjectStore(s.ObjectStore)
	}
	if s.Mail != nil {
		server.SetMail(s.Mail)
	}
	if s.HostMetrics != nil {
		server.SetHostMetrics(s.HostMetrics)
	}
	if s.DockerStats != nil {
		server.SetDockerMetrics(s.DockerStats)
	}
	if s.VolumeBackups != nil {
		server.SetVolumeBackups(s.VolumeBackups)
	}
	if s.PanelBackups != nil {
		server.SetPanelBackups(s.PanelBackups)
	}
	if s.Agents != nil {
		server.SetAgents(s.Agents)
	}
	if ex := s.Executor; ex != nil {
		server.SetRegistryChecker(ex)
		server.SetProjectNetworkCleanup(ex.RemoveProjectNetworks)
		server.SetProjectMigrator(s.Workers, s.dataDir)
		if s.swarm {
			server.SetSwarm(ex, s.swarmReplicas)
		} else {
			server.SetMigration(ex, s.dataDir)
		}
		server.SetWireGuard(func(ctx context.Context, command string) (string, error) {
			var out strings.Builder
			code, err := ex.RunHostCommand(ctx, s.helperImage, "", command, &out)
			if err == nil && code != 0 {
				err = fmt.Errorf("host command exited %d", code)
			}
			return out.String(), err
		})
	}
	server.SetUpdater(s.Updater)
	server.ConfigureSettings(notify.New(st, slog.Default(), nil), s.HostTerminalImage != "")
	return server
}
