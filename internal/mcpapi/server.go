// Package mcpapi adapts the v0.44.0 panel API for in-process MCP calls.
// Laravel owns HTTP routing, sessions and OAuth. Only the MCP transport
// is mounted publicly. The private mux also serves the api_request tool.
package mcpapi

import (
	"app/internal/account"
	"app/internal/agent"
	"app/internal/brand"
	"app/internal/database"
	"app/internal/gitsource"
	"app/internal/mail"
	"app/internal/notify"
	"app/internal/powerdns"
	"app/internal/storage"
	"app/internal/store"
	"app/internal/wireguard"
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

type Server struct {
	projectMigrator       projectMigrator
	removeProjectNetworks func(context.Context, string) error
	swarm                 SwarmManager
	swarmReplicas         int
	hybrid                hybridDocker
	migrationDir          string
	migrating             sync.Mutex
	wgRun                 wireguard.Runner
	agents                *agent.Service
	dokployHTTP           *http.Client // injected only by Dokploy import tests

	loginFlows    loginFlows
	notifier      *notify.Service
	hostAvailable bool
	weakPasswords bool
	// multiTenant: the panel is shared by organisations that must not reach the server
	// itself (see scope.go). Off, everything works as for one company.
	multiTenant bool
	store       *store.Store
	accounts    *account.Service
	log         *slog.Logger
	version     string

	proxy    ProxyApplier
	deployer Deployer
	updater  Updater

	git           *gitsource.Service
	metrics       HostMetrics
	dockerMetrics DockerMetrics
	buildDefaults store.BuildLimits

	orphans       OrphanContainers
	volumeBackups VolumeBackups

	registryCheck RegistryChecker
	s3Test        S3Tester
	registry      BuiltinRegistry
	databases     *database.Service

	panelBackups  PanelBackups
	objectStore   ObjectStore
	mail          MailServer
	dnsServer     *powerdns.Server
	authPublicURL string

	logPoll time.Duration // how often a deployment log stream looks for new lines

	// Seams for tests.
	lookupHost  func(ctx context.Context, host string) ([]string, error)
	mailDNS     func(ctx context.Context, rec mail.Record) (status string, found []string)
	serverAddrs func() []string
}

func New(st *store.Store, accounts *account.Service, log *slog.Logger, version string) *Server {
	return &Server{
		store:    st,
		accounts: accounts,
		log:      log,
		version:  version,

		logPoll: 300 * time.Millisecond,

		lookupHost: net.DefaultResolver.LookupHost,
		mailDNS: func(ctx context.Context, rec mail.Record) (string, []string) {
			return lookupMailRecord(ctx, net.DefaultResolver, rec)
		},
		serverAddrs: publicAddrs,
		s3Test:      storage.Test,
	}
}

func (s *Server) Handler() http.Handler {
	return s.mcpHandler(s.recoverPanics(s.logRequests(s.routes())))
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	sessionRequired := func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "session_required", "this endpoint needs a signed-in browser session, not an API token")
	}
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("GET /api/orgs", s.requireAuth(s.handleListOrgs))
	mux.HandleFunc("POST /api/orgs", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/platform/orgs", s.requireAuth(platformOnly(s.handlePlatformOrgs)))
	mux.HandleFunc("PUT /api/platform/orgs/{id}/status", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/auth/security", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/auth/sessions/others", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/auth/github/config", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/auth/github/link", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/register/begin", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/register/finish", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/host-unlock/begin", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/host-unlock/finish", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/confirm/begin", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/auth/passkeys/confirm/finish", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/auth/passkeys/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/users", s.requireAuth(sessionRequired))
	mux.HandleFunc("PATCH /api/users/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/users/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/invites", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/invites", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/invites/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/invites/mail", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/users/{id}/make-owner", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/settings/panel", s.requireAuth(s.handleGetPanelSettings))
	mux.HandleFunc("PUT /api/settings/panel", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/settings/panel/dns", s.requireAuth(s.handlePanelDNS))
	mux.HandleFunc("GET /api/settings/builds", s.requireAuth(s.handleGetBuildSettings))
	mux.HandleFunc("PUT /api/settings/builds", s.requireAuth(s.handlePutBuildSettings))
	mux.HandleFunc("DELETE /api/settings/builds", s.requireAuth(s.handleResetBuildSettings))
	mux.HandleFunc("GET /api/settings/panel-backup", s.requireAuth(s.handleGetPanelBackup))
	mux.HandleFunc("PUT /api/settings/panel-backup", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/settings/panel-backup/run", s.requireAuth(adminOnly(s.handleRunPanelBackup)))
	mux.HandleFunc("GET /api/settings/panel-backup/backups", s.requireAuth(adminOnly(s.handleListPanelBackups)))
	mux.HandleFunc("GET /api/settings/panel-backup/backups/{name}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/settings/panel-backup/backups/{name}/inspect", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/settings/panel-backup/backups/{name}/restore", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/onboarding", s.requireAuth(s.handleGetOnboarding))
	mux.HandleFunc("POST /api/onboarding/complete", s.requireAuth(s.handleCompleteOnboarding))
	mux.HandleFunc("GET /api/apps/{id}/volume-backups", s.requireAuth(s.handleAppVolumeBackups))
	mux.HandleFunc("POST /api/apps/{id}/volume-backups", s.requireAuth(s.handleStartVolumeBackup))
	mux.HandleFunc("POST /api/volume-backups/{id}/restore", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/volume-backups/{id}", s.requireAuth(adminOnly(s.handleDeleteVolumeBackup)))
	mux.HandleFunc("GET /api/orphans", s.requireAuth(adminOnly(s.handleListOrphans)))
	mux.HandleFunc("DELETE /api/orphans/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/updates", s.requireAuth(s.handleGetUpdates))
	mux.HandleFunc("POST /api/updates/check", s.requireAuth(s.handleCheckUpdates))
	mux.HandleFunc("POST /api/updates/apply", s.requireAuth(adminOnly(s.handleApplyUpdate)))
	mux.HandleFunc("PUT /api/updates/settings", s.requireAuth(adminOnly(s.handleUpdateSettings)))
	mux.HandleFunc("GET /api/tokens", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/tokens", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/cli/authorize", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/cli/logout", s.requireAuth(s.handleCLILogout))
	mux.HandleFunc("GET /api/mcp", s.requireAuth(s.handleMCPInfo))
	mux.HandleFunc("POST /api/oauth/authorize/check", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/oauth/authorize", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/oauth/grants", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/oauth/grants/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/git-sources", s.requireAuth(s.withGit(s.handleListGitSources)))
	mux.HandleFunc("POST /api/git-sources/gitlab", s.requireAuth(s.withGit(s.handleAddGitLab)))
	mux.HandleFunc("POST /api/git-sources/deploy-key", s.requireAuth(s.withGit(s.handleAddDeployKey)))
	mux.HandleFunc("POST /api/git-sources/github", s.requireAuth(s.withGit(s.handleStartGitHub)))
	mux.HandleFunc("DELETE /api/git-sources/{id}", s.requireAuth(s.withGit(s.handleDeleteGitSource)))
	mux.HandleFunc("GET /api/git-sources/{id}/repos", s.requireAuth(s.withGit(s.handleGitSourceRepos)))
	mux.HandleFunc("GET /api/git-sources/{id}/branches", s.requireAuth(s.withGit(s.handleGitSourceBranches)))
	mux.HandleFunc("GET /api/registries", s.requireAuth(s.handleListRegistries))
	mux.HandleFunc("POST /api/registries", s.requireAuth(s.handleAddRegistry))
	mux.HandleFunc("DELETE /api/registries/{id}", s.requireAuth(s.handleDeleteRegistry))
	mux.HandleFunc("GET /api/mail/server", s.requireAuth(s.handleGetMailServer))
	mux.HandleFunc("PUT /api/mail/server", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/mail/relay", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/mail/relay", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/mail/queue", s.requireAuth(adminOnly(s.handleListMailQueue)))
	mux.HandleFunc("POST /api/mail/queue/{id}/retry", s.requireAuth(adminOnly(s.handleRetryMailQueue)))
	mux.HandleFunc("DELETE /api/mail/queue/{id}", s.requireAuth(adminOnly(s.handleDeleteMailQueue)))
	mux.HandleFunc("GET /api/mail/domains", s.requireAuth(s.handleListMailDomains))
	mux.HandleFunc("POST /api/mail/domains", s.requireAuth(adminOnly(s.handleCreateMailDomain)))
	mux.HandleFunc("GET /api/mail/domains/{id}", s.requireAuth(s.handleGetMailDomain))
	mux.HandleFunc("PATCH /api/mail/domains/{id}", s.requireAuth(adminOnly(s.handleUpdateMailDomain)))
	mux.HandleFunc("POST /api/mail/domains/{id}/verify", s.requireAuth(adminOnly(s.handleVerifyMailDomain)))
	mux.HandleFunc("DELETE /api/mail/domains/{id}", s.requireAuth(adminOnly(s.handleDeleteMailDomain)))
	mux.HandleFunc("GET /api/mail/domains/{id}/forwards", s.requireAuth(s.handleListMailForwards))
	mux.HandleFunc("POST /api/mail/domains/{id}/forwards", s.requireAuth(adminOnly(s.handleCreateMailForward)))
	mux.HandleFunc("PUT /api/mail/forwards/{id}", s.requireAuth(adminOnly(s.handleUpdateMailForward)))
	mux.HandleFunc("DELETE /api/mail/forwards/{id}", s.requireAuth(adminOnly(s.handleDeleteMailForward)))
	mux.HandleFunc("POST /api/mail/domains/{id}/smtp", s.requireAuth(adminOnly(s.handleCreateDomainSMTP)))
	mux.HandleFunc("GET /api/mail/domains/{id}/accounts", s.requireAuth(s.handleListMailAccounts))
	mux.HandleFunc("POST /api/mail/domains/{id}/accounts", s.requireAuth(adminOnly(s.handleCreateMailAccount)))
	mux.HandleFunc("PATCH /api/mail/accounts/{id}", s.requireAuth(adminOnly(s.handleUpdateMailAccount)))
	mux.HandleFunc("PUT /api/mail/accounts/{id}/password", s.requireAuth(adminOnly(s.handleSetMailPassword)))
	mux.HandleFunc("DELETE /api/mail/accounts/{id}", s.requireAuth(adminOnly(s.handleDeleteMailAccount)))
	mux.HandleFunc("GET /api/mail/accounts/{id}/app-passwords", s.requireAuth(s.handleListAppPasswords))
	mux.HandleFunc("POST /api/mail/accounts/{id}/app-passwords", s.requireAuth(adminOnly(s.handleCreateAppPassword)))
	mux.HandleFunc("DELETE /api/mail/accounts/{id}/app-passwords/{password}", s.requireAuth(adminOnly(s.handleDeleteAppPassword)))
	mux.HandleFunc("POST /api/mail/accounts/{id}/notification-channel", s.requireAuth(adminOnly(s.handleMailNotificationChannel)))
	mux.HandleFunc("GET /api/apps/{id}/mail", s.requireAuth(s.handleGetAppMail))
	mux.HandleFunc("PUT /api/apps/{id}/mail", s.requireAuth(s.handleConnectAppMail))
	mux.HandleFunc("DELETE /api/apps/{id}/mail", s.requireAuth(s.handleDisconnectAppMail))
	mux.HandleFunc("GET /api/object-store", s.requireAuth(s.handleGetObjectStore))
	mux.HandleFunc("PUT /api/object-store", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/object-store/buckets", s.requireAuth(s.handleListBuckets))
	mux.HandleFunc("POST /api/object-store/buckets", s.requireAuth(s.handleCreateBucket))
	mux.HandleFunc("DELETE /api/object-store/buckets/{name}", s.requireAuth(s.handleDeleteBucket))
	mux.HandleFunc("GET /api/object-store/keys", s.requireAuth(s.handleListAccessKeys))
	mux.HandleFunc("POST /api/object-store/keys", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/object-store/keys/{id}", s.requireAuth(s.handleDeleteAccessKey))
	mux.HandleFunc("GET /api/registry/settings", s.requireAuth(s.handleGetRegistrySettings))
	mux.HandleFunc("PUT /api/registry/settings", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/registry/tokens", s.requireAuth(s.handleListRegistryTokens))
	mux.HandleFunc("POST /api/registry/tokens", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/registry/tokens/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/registry/repositories", s.requireAuth(s.handleListRepositories))
	mux.HandleFunc("DELETE /api/registry/repositories/{repo...}", s.requireAuth(s.handleDeleteRepositoryTag))
	mux.HandleFunc("POST /api/registry/gc", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/apps/{id}/push-deploy", s.requireAuth(s.handleSetPushDeploy))
	mux.HandleFunc("GET /api/s3-connections", s.requireAuth(s.handleListS3))
	mux.HandleFunc("POST /api/s3-connections", s.requireAuth(s.handleAddS3))
	mux.HandleFunc("POST /api/s3-connections/{id}/test", s.requireAuth(s.handleTestS3))
	mux.HandleFunc("DELETE /api/s3-connections/{id}", s.requireAuth(s.handleDeleteS3))

	mux.HandleFunc("GET /api/vpcs", s.requireAuth(s.handleVPCs))
	mux.HandleFunc("GET /api/projects", s.requireAuth(s.handleListProjects))
	mux.HandleFunc("GET /api/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("GET /api/metrics/host/history", s.requireAuth(s.handleResourceMetrics(store.MetricHost)))
	mux.HandleFunc("GET /api/database-engines", s.requireAuth(s.handleDatabaseEngines))
	mux.HandleFunc("GET /api/database-operations/active", s.requireAuth(s.handleActiveDatabaseOperations))
	mux.HandleFunc("GET /api/database-operations/{id}", s.requireAuth(s.handleGetDatabaseOperation))
	mux.HandleFunc("GET /api/databases", s.requireAuth(s.handleListDatabases))
	mux.HandleFunc("POST /api/databases", s.requireAuth(s.handleCreateDatabase))
	mux.HandleFunc("GET /api/databases/{id}", s.requireAuth(s.handleGetDatabase))
	mux.HandleFunc("PUT /api/databases/{id}/placement", s.requireAuth(sessionRequired))
	mux.HandleFunc("PATCH /api/databases/{id}", s.requireAuth(s.handleUpdateDatabase))
	mux.HandleFunc("GET /api/databases/{id}/connection", s.requireAuth(sessionRequired))
	mux.HandleFunc("/api/databases/{id}/adminer/", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/databases/{id}/public", s.requireAuth(s.handleDatabasePublic))
	mux.HandleFunc("PUT /api/databases/{id}/public", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/databases/{id}/public/certificate", s.requireAuth(s.handleDatabaseCertificate))
	mux.HandleFunc("GET /api/databases/{id}/logs", s.requireAuth(s.handleDatabaseLogs))
	mux.HandleFunc("GET /api/databases/{id}/backup-policies", s.requireAuth(s.handleBackupPolicies))
	mux.HandleFunc("PUT /api/databases/{id}/backup-policies", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/databases/{id}/backups", s.requireAuth(s.handleDatabaseBackups))
	mux.HandleFunc("POST /api/databases/{id}/backups", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/databases/{id}/backups/{backup}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/database-backups/orphaned", s.requireAuth(s.handleOrphanBackups))
	mux.HandleFunc("DELETE /api/database-backups/orphaned/{backup}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/database-backups/orphaned/{backup}/restore", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/restore-instance", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/restore", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/databases/{id}/catalog", s.requireAuth(s.handleDatabaseCatalog))
	mux.HandleFunc("POST /api/databases/{id}/databases", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/users", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/databases/{id}/databases/{database}", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/databases/{id}/users/{user}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/catalog/sync", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/users/{user}/password", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/databases/{id}/grants", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/databases/{id}/users/{user}/connection", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/databases/{id}/{action}", s.requireAuth(s.handleDatabaseAction))
	mux.HandleFunc("DELETE /api/databases/{id}", s.requireAuth(s.handleDeleteDatabase))

	mux.HandleFunc("GET /api/agent-engines", s.requireAuth(s.handleAgentEngines))
	mux.HandleFunc("GET /api/agent-operations", s.requireAuth(s.handleAgentOperations))
	mux.HandleFunc("GET /api/agents", s.requireAuth(s.handleListAgents))
	mux.HandleFunc("POST /api/agents", s.requireAuth(s.handleCreateAgent))
	mux.HandleFunc("GET /api/agents/{id}", s.requireAuth(s.handleGetAgent))
	mux.HandleFunc("PATCH /api/agents/{id}", s.requireAuth(s.handleUpdateAgent))
	mux.HandleFunc("DELETE /api/agents/{id}", s.requireAuth(s.handleDeleteAgent))
	mux.HandleFunc("GET /api/agents/{id}/logs", s.requireAuth(s.handleAgentLogs))
	mux.HandleFunc("GET /api/agents/{id}/metrics", s.requireAuth(s.handleResourceMetrics("agent")))
	mux.HandleFunc("GET /api/agents/{id}/usage", s.requireAuth(s.handleAgentUsage))
	mux.HandleFunc("GET /api/agents/{id}/terminal", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/agents/{id}/{action}", s.requireAuth(s.handleAgentAction))
	mux.HandleFunc("POST /api/projects", s.requireAuth(s.handleCreateProject))
	mux.HandleFunc("GET /api/projects/{id}", s.requireAuth(s.handleGetProject))
	mux.HandleFunc("PATCH /api/projects/{id}", s.requireAuth(s.handleUpdateProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.requireAuth(s.handleDeleteProject))
	mux.HandleFunc("GET /api/projects/{id}/network", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/projects/{id}/network", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/projects/{id}/environment", s.requireAuth(s.handleGetProjectEnv))
	mux.HandleFunc("PUT /api/projects/{id}/environment", s.requireAuth(s.handlePutProjectEnv))
	mux.HandleFunc("GET /api/projects/{id}/apps", s.requireAuth(s.handleListApps))
	mux.HandleFunc("GET /api/projects/{id}/databases", s.requireAuth(s.handleProjectDatabases))
	mux.HandleFunc("POST /api/projects/{id}/apps", s.requireAuth(s.handleCreateApp))
	mux.HandleFunc("DELETE /api/projects/{id}/apps", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/projects/{id}/compose", s.requireAuth(s.handleImportCompose))
	mux.HandleFunc("POST /api/projects/{id}/import/caprover", s.requireAuth(s.handleImportCapRover))
	mux.HandleFunc("POST /api/projects/{id}/import/dokploy", s.requireAuth(s.handleImportDokploy))
	mux.HandleFunc("GET /api/templates", s.requireAuth(s.handleListTemplates))
	mux.HandleFunc("POST /api/apps/{id}/database", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/projects/{id}/templates/{template}", s.requireAuth(s.handleCreateFromTemplate))
	mux.HandleFunc("GET /api/apps/{id}", s.requireAuth(s.handleGetApp))
	mux.HandleFunc("GET /api/apps/problems", s.requireAuth(s.handleAppProblems))
	mux.HandleFunc("PUT /api/apps/{id}/vpc", s.requireAuth(s.handleAppVPC))
	mux.HandleFunc("PATCH /api/apps/{id}", s.requireAuth(s.handleUpdateApp))
	mux.HandleFunc("DELETE /api/apps/{id}", s.requireAuth(s.handleDeleteApp))
	mux.HandleFunc("POST /api/apps/{id}/deploy", s.requireAuth(s.handleDeploy))
	mux.HandleFunc("POST /api/apps/{id}/start", s.requireAuth(s.handleAppAction("start")))
	mux.HandleFunc("POST /api/apps/{id}/stop", s.requireAuth(s.handleAppAction("stop")))
	mux.HandleFunc("POST /api/apps/{id}/restart", s.requireAuth(s.handleAppAction("restart")))
	mux.HandleFunc("GET /api/apps/{id}/deployments", s.requireAuth(s.handleListDeployments))
	mux.HandleFunc("GET /api/apps/{id}/logs/stream", s.requireAuth(s.handleAppLogStream))
	mux.HandleFunc("GET /api/apps/{id}/terminal", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/host/terminal", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/host/terminal/settings", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/host/terminal/settings", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/host/terminal/unlock", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/cron-jobs", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/cron-jobs/schedule", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/cron-jobs", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/cron-jobs/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/cron-jobs/{id}/enabled", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/cron-jobs/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/cron-jobs/{id}/run", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/cron-jobs/{id}/runs", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/apps/{id}/routes", s.requireAuth(s.handleAppRoutes))
	mux.HandleFunc("GET /api/notifications/kinds", s.requireAuth(s.handleNotificationKinds))
	mux.HandleFunc("GET /api/notification-channels", s.requireAuth(s.handleListChannels))
	mux.HandleFunc("POST /api/notification-channels", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/notification-channels/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/notification-channels/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/notification-channels/{id}/test", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/alert-rules", s.requireAuth(s.handleListRules))
	mux.HandleFunc("POST /api/alert-rules", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/alert-rules/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("DELETE /api/alert-rules/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/apps/{id}/metrics", s.requireAuth(s.handleResourceMetrics("app")))
	mux.HandleFunc("GET /api/databases/{id}/metrics", s.requireAuth(s.handleResourceMetrics("database")))
	mux.HandleFunc("GET /api/routes", s.requireAuth(s.handleListRoutes))
	mux.HandleFunc("POST /api/routes", s.requireAuth(s.handleCreateRoute))
	mux.HandleFunc("PATCH /api/routes/{id}", s.requireAuth(s.handleUpdateRoute))
	mux.HandleFunc("DELETE /api/routes/{id}", s.requireAuth(s.handleDeleteRoute))
	mux.HandleFunc("GET /api/redirects", s.requireAuth(s.handleListRedirects))
	mux.HandleFunc("POST /api/redirects", s.requireAuth(s.handleCreateRedirect))
	mux.HandleFunc("DELETE /api/redirects/{id}", s.requireAuth(s.handleDeleteRedirect))
	mux.HandleFunc("GET /api/apps/{id}/health-check", s.requireAuth(s.handleGetHealthCheck))
	mux.HandleFunc("PUT /api/apps/{id}/health-check", s.requireAuth(s.handleSetHealthCheck))
	mux.HandleFunc("GET /api/apps/{id}/deploy-hook", s.requireAuth(s.handleGetDeployHook))
	mux.HandleFunc("POST /api/apps/{id}/deploy-hook", s.requireAuth(s.handleNewDeployHook))
	mux.HandleFunc("DELETE /api/apps/{id}/deploy-hook", s.requireAuth(s.handleDeleteDeployHook))
	mux.HandleFunc("GET /api/deployments/active", s.requireAuth(s.handleActiveDeployments))
	mux.HandleFunc("GET /api/deployments/{id}", s.requireAuth(s.handleGetDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/cancel", s.requireAuth(s.handleCancelDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/rollback", s.requireAuth(s.handleRollback))
	mux.HandleFunc("GET /api/deployments/{id}/log", s.requireAuth(s.handleDeploymentLog))
	mux.HandleFunc("GET /api/deployments/{id}/log/stream", s.requireAuth(s.handleDeploymentLogStream))
	mux.HandleFunc("PATCH /api/hosts/{hostname}", s.requireAuth(s.handleUpdateHost))
	mux.HandleFunc("DELETE /api/hosts/{hostname}", s.requireAuth(s.handleDeleteHost))
	mux.HandleFunc("GET /api/hosts/{hostname}/dns", s.requireAuth(s.handleHostDNS))
	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleListEvents))
	mux.HandleFunc("GET /api/events/search", s.requireAuth(s.handleSearchEvents))
	mux.HandleFunc("GET /api/host/metrics", s.requireAuth(s.handleHostMetrics))
	mux.HandleFunc("POST /api/docker/wireguard/peers", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/docker/migration", s.requireAuth(sessionRequired))
	mux.HandleFunc("POST /api/docker/migration", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/docker/runtime/{id}", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/docker/nodes", s.requireAuth(sessionRequired))
	mux.HandleFunc("PUT /api/docker/nodes/{id}/availability", s.requireAuth(sessionRequired))
	mux.HandleFunc("GET /api/docker/metrics", s.requireAuth(s.handleDockerMetrics))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "unhealthy", "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleMeta is public: the web app reads the product name and setup state from here.
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	required, err := s.accounts.SetupRequired(r.Context())
	if err != nil {
		s.internal(w, "meta", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           brand.Name,
		"slug":           brand.Slug,
		"version":        s.version,
		"api_version":    APIVersion,
		"setup_required": required,
		"weak_passwords": s.weakPasswords,
	})
}

func (s *Server) internal(w http.ResponseWriter, what string, err error) {
	s.log.Error(what, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal server error")
}
