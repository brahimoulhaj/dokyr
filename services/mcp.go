package services

import (
	"app/internal/notify"
	"context"
	"log/slog"
	"net/http"

	"app/internal/account"
	"app/internal/brand"
	"app/internal/mcpapi"
	"app/internal/store"
)

// MCPHandler wires the v0.44 tool API to the same runtime as the Laravel handlers.
// Its private mux is only reachable through bearer-authenticated MCP requests.
func (s *Services) MCPHandler(st *store.Store, publicURL string, limits store.BuildLimits) http.Handler {
	return s.PanelAPI(st, publicURL, limits).Handler()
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
	if s.Executor != nil {
		server.SetRegistryChecker(s.Executor)
	}
	server.SetUpdater(s.Updater)
	server.ConfigureSettings(notify.New(context.Background(), st, slog.Default(), nil), s.HostTerminalImage != "")
	return server
}
