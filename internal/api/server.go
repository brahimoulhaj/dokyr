// Package api is the panel's HTTP surface: the JSON API under /api and the embedded web app.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"panel/internal/account"
	"panel/internal/agent"
	"panel/internal/brand"
	"panel/internal/database"
	"panel/internal/gitsource"
	"panel/internal/mail"
	"panel/internal/powerdns"
	"panel/internal/proxy"
	"panel/internal/storage"
	"panel/internal/store"
	"panel/internal/wireguard"
)

type Server struct {
	projectMigrator       projectMigrator
	removeProjectNetworks func(context.Context, string) error

	// multiTenant: the panel is shared by organisations that must not reach the server
	// itself (see scope.go). Off, everything works as for one company.
	multiTenant    bool
	store          *store.Store
	accounts       *account.Service
	log            *slog.Logger
	version        string
	web            fs.FS
	authRate       *rateLimiter
	hookRate       *rateLimiter // webhook calls per IP
	tokenRate      *rateLimiter // OAuth token requests per IP
	proxy          ProxyApplier
	deployer       Deployer
	updater        Updater
	hostTerminal   HostTerminal
	hostUnlocks    hostUnlocks
	confirmed      confirmations
	pushes         recentPushes
	proxyToken     string // what the proxy proves itself with; see clientIP
	cronJobs       CronJobs
	git            *gitsource.Service
	metrics        HostMetrics
	dockerMetrics  DockerMetrics
	swarm          SwarmManager
	swarmReplicas  int
	hybrid         hybridDocker
	migrationDir   string
	migrating      sync.Mutex
	wgRun          wireguard.Runner
	buildDefaults  store.BuildLimits
	restart        func() // restarts the panel; nil = it cannot restart itself
	orphans        OrphanContainers
	volumeBackups  VolumeBackups
	weakPasswords  bool // development: the UI drops its minimum password lengths too
	registryCheck  RegistryChecker
	s3Test         S3Tester
	registry       BuiltinRegistry
	databases      *database.Service
	agents         *agent.Service
	notifier       Notifier
	panelBackups   PanelBackups
	objectStore    ObjectStore
	dnsServer      *powerdns.Server
	mail           MailServer
	mailChange     sync.Mutex // protects the mail queue tail
	mailTail       chan struct{}
	mailDNSWrite   sync.Mutex // excludes domain removal during DNS writes
	authPublicURL  string
	loginFlows     loginFlows
	cliGrants      cliGrants    // remote CLI sign-ins waiting for their exchange
	oauthCodes     oauthCodes   // OAuth approvals waiting for their exchange
	authHTTPClient *http.Client // injected only by OAuth tests
	dokployHTTP    *http.Client // injected only by Dokploy import tests

	logPoll  time.Duration // how often a deployment log stream looks for new lines
	stop     chan struct{} // closed when the server shuts down; ends open streams
	stopOnce sync.Once

	// Seams for tests.
	lookupHost  func(ctx context.Context, host string) ([]string, error)
	mailDNS     func(ctx context.Context, rec mail.Record) (status string, found []string)
	serverAddrs func() []string
}

func New(st *store.Store, accounts *account.Service, log *slog.Logger, version string, web fs.FS) *Server {
	return &Server{
		store:    st,
		accounts: accounts,
		log:      log,
		version:  version,
		web:      web,
		authRate: newRateLimiter(10, 5*time.Minute),
		hookRate: newRateLimiter(60, time.Minute),
		// OAuth token exchanges and refreshes: an agent refreshes about once an hour.
		tokenRate: newRateLimiter(60, time.Minute),

		logPoll: 300 * time.Millisecond,
		stop:    make(chan struct{}),

		lookupHost: net.DefaultResolver.LookupHost,
		mailDNS: func(ctx context.Context, rec mail.Record) (string, []string) {
			return lookupMailRecord(ctx, net.DefaultResolver, rec)
		},
		serverAddrs: publicAddrs,
		s3Test:      storage.Test,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/meta", s.handleMeta)

	mux.HandleFunc("POST /api/setup", s.limit(s.authRate, s.handleSetup))
	mux.HandleFunc("POST /api/auth/login", s.limit(s.authRate, s.handleLogin))
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("GET /api/orgs", s.requireAuth(s.handleListOrgs))
	mux.HandleFunc("POST /api/orgs", s.requireAuth(sessionOnly(platformOnly(s.handleCreateOrg))))
	mux.HandleFunc("GET /api/platform/orgs", s.requireAuth(platformOnly(s.handlePlatformOrgs)))
	mux.HandleFunc("PUT /api/platform/orgs/{id}/status", s.requireAuth(sessionOnly(platformOnly(s.handleSetOrgStatus))))
	mux.HandleFunc("GET /api/auth/methods", s.handleLoginMethods)
	mux.HandleFunc("GET /api/auth/security", s.requireAuth(sessionOnly(s.handleSecuritySettings)))
	mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(sessionOnly(s.handleListSessions)))
	mux.HandleFunc("DELETE /api/auth/sessions/others", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleDeleteOtherSessions))))
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleDeleteSession))))
	mux.HandleFunc("PUT /api/auth/github/config", s.requireAuth(sessionOnly(adminOnly(s.limit(s.authRate, s.handleSaveGitHubLogin)))))
	mux.HandleFunc("POST /api/auth/github/start", s.limit(s.authRate, s.handleStartGitHubLogin))
	mux.HandleFunc("GET "+githubSetupCallback, s.requireAuth(sessionOnly(adminOnly(s.limit(s.authRate, s.handleGitHubSetupCallback)))))
	mux.HandleFunc("GET "+githubLoginCallback, s.limit(s.authRate, s.handleGitHubLoginCallback))
	mux.HandleFunc("DELETE /api/auth/github/link", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleUnlinkGitHub))))
	mux.HandleFunc("POST /api/auth/passkeys/register/begin", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleBeginPasskeyRegistration))))
	mux.HandleFunc("POST /api/auth/passkeys/register/finish", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleFinishPasskeyRegistration))))
	mux.HandleFunc("POST /api/auth/passkeys/login/begin", s.limit(s.authRate, s.handleBeginPasskeyLogin))
	mux.HandleFunc("POST /api/auth/passkeys/login/finish", s.limit(s.authRate, s.handleFinishPasskeyLogin))
	mux.HandleFunc("POST /api/auth/passkeys/host-unlock/begin", s.requireAuth(sessionOnly(adminOnly(s.limit(s.authRate, s.handleBeginHostUnlockPasskey)))))
	mux.HandleFunc("POST /api/auth/passkeys/host-unlock/finish", s.requireAuth(sessionOnly(adminOnly(s.limit(s.authRate, s.handleFinishHostUnlockPasskey)))))
	mux.HandleFunc("POST /api/auth/passkeys/confirm/begin", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleBeginConfirmPasskey))))
	mux.HandleFunc("POST /api/auth/passkeys/confirm/finish", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleFinishConfirmPasskey))))
	mux.HandleFunc("DELETE /api/auth/passkeys/{id}", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleDeletePasskey))))

	mux.HandleFunc("GET /api/users", s.requireAuth(sessionOnly(ownerOnly(s.handleListUsers))))
	mux.HandleFunc("PATCH /api/users/{id}", s.requireAuth(sessionOnly(ownerOnly(s.handleUpdateUser))))
	mux.HandleFunc("DELETE /api/users/{id}", s.requireAuth(sessionOnly(ownerOnly(s.handleDeleteUser))))
	mux.HandleFunc("GET /api/invites", s.requireAuth(sessionOnly(ownerOnly(s.handleListInvites))))
	mux.HandleFunc("POST /api/invites", s.requireAuth(sessionOnly(ownerOnly(s.handleCreateInvite))))
	mux.HandleFunc("DELETE /api/invites/{id}", s.requireAuth(sessionOnly(ownerOnly(s.handleDeleteInvite))))
	mux.HandleFunc("GET /api/invites/mail", s.requireAuth(sessionOnly(ownerOnly(s.handleInviteMail))))
	mux.HandleFunc("POST /api/users/{id}/make-owner", s.requireAuth(sessionOnly(ownerOnly(s.limit(s.authRate, s.handleMakeOwner)))))
	mux.HandleFunc("POST /api/users/{id}/transfer", s.requireAuth(sessionOnly(ownerOnly(s.limit(s.authRate, s.handleTransferOwnership)))))
	mux.HandleFunc("POST /api/invites/lookup", s.limit(s.authRate, s.handleLookupInvite))
	mux.HandleFunc("POST /api/invites/accept", s.limit(s.authRate, s.handleAcceptInvite))

	mux.HandleFunc("GET /api/settings/panel", s.requireAuth(s.handleGetPanelSettings))
	// The panel's own address: changing it moves where everyone signs in.
	mux.HandleFunc("PUT /api/settings/panel", s.requireAuth(sessionOnly(adminOnly(s.handlePutPanelSettings))))
	mux.HandleFunc("GET /api/settings/panel/dns", s.requireAuth(s.handlePanelDNS))

	mux.HandleFunc("GET /api/settings/builds", s.requireAuth(s.handleGetBuildSettings))
	mux.HandleFunc("PUT /api/settings/builds", s.requireAuth(s.handlePutBuildSettings))
	mux.HandleFunc("DELETE /api/settings/builds", s.requireAuth(s.handleResetBuildSettings))
	mux.HandleFunc("GET /api/settings/panel-backup", s.requireAuth(s.handleGetPanelBackup))
	mux.HandleFunc("PUT /api/settings/panel-backup", s.requireAuth(sessionOnly(adminOnly(s.handlePutPanelBackup))))
	mux.HandleFunc("POST /api/settings/panel-backup/run", s.requireAuth(adminOnly(s.handleRunPanelBackup)))
	mux.HandleFunc("GET /api/settings/panel-backup/backups", s.requireAuth(adminOnly(s.handleListPanelBackups)))
	mux.HandleFunc("GET /api/settings/panel-backup/backups/{name}", s.requireAuth(sessionOnly(adminOnly(s.handleDownloadPanelBackup))))
	mux.HandleFunc("POST /api/settings/panel-backup/backups/{name}/inspect", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleInspectPanelBackup))))
	mux.HandleFunc("POST /api/settings/panel-backup/backups/{name}/restore", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleRestorePanelBackup))))

	mux.HandleFunc("GET /api/onboarding", s.requireAuth(s.handleGetOnboarding))
	mux.HandleFunc("POST /api/onboarding/complete", s.requireAuth(s.handleCompleteOnboarding))
	mux.HandleFunc("PUT /api/onboarding/checklist", s.requireAuth(sessionOnly(platformOnly(adminOnly(s.handlePutChecklist)))))

	mux.HandleFunc("GET /api/backups", s.requireAuth(s.handleBackupOverview))
	mux.HandleFunc("GET /api/apps/{id}/volume-backups", s.requireAuth(s.handleAppVolumeBackups))
	mux.HandleFunc("POST /api/apps/{id}/volume-backups", s.requireAuth(s.handleStartVolumeBackup))
	mux.HandleFunc("POST /api/volume-backups/{id}/restore", s.requireAuth(sessionOnly(adminOnly(s.handleRestoreVolumeBackup))))
	mux.HandleFunc("DELETE /api/volume-backups/{id}", s.requireAuth(adminOnly(s.handleDeleteVolumeBackup)))
	mux.HandleFunc("GET /api/orphans", s.requireAuth(adminOnly(s.handleListOrphans)))
	mux.HandleFunc("DELETE /api/orphans/{id}", s.requireAuth(sessionOnly(adminOnly(s.handleRemoveOrphan))))
	mux.HandleFunc("GET /api/updates", s.requireAuth(s.handleGetUpdates))
	mux.HandleFunc("POST /api/updates/check", s.requireAuth(s.handleCheckUpdates))
	mux.HandleFunc("POST /api/updates/apply", s.requireAuth(adminOnly(s.handleApplyUpdate)))
	mux.HandleFunc("PUT /api/updates/settings", s.requireAuth(adminOnly(s.handleUpdateSettings)))

	mux.HandleFunc("GET /api/tokens", s.requireAuth(sessionOnly(s.handleListTokens)))
	mux.HandleFunc("POST /api/tokens", s.requireAuth(sessionOnly(s.handleCreateToken)))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.requireAuth(sessionOnly(s.handleDeleteToken)))
	mux.HandleFunc("POST /api/cli/authorize", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleCLIAuthorize))))
	mux.HandleFunc("POST /api/cli/token", s.limit(s.authRate, s.handleCLIToken))
	mux.HandleFunc("POST /api/cli/logout", s.requireAuth(s.handleCLILogout))

	// AI agents: the MCP endpoint and the OAuth server that lets them sign in (mcp.go,
	// oauth.go). Outside /api/: these answer other origins and never read the cookie.
	mux.HandleFunc("GET /api/mcp", s.requireAuth(s.handleMCPInfo))
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", corsPreflight(s.handleProtectedResourceMetadata))
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", corsPreflight(s.handleProtectedResourceMetadata))
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", corsPreflight(s.handleAuthorizationServerMetadata))
	mux.HandleFunc("OPTIONS /.well-known/", corsPreflight(nil))
	mux.HandleFunc("/oauth/register", corsPreflight(postOnly(s.limit(s.authRate, s.handleOAuthRegister))))
	mux.HandleFunc("/oauth/token", corsPreflight(postOnly(s.limit(s.tokenRate, s.handleOAuthToken))))
	mux.HandleFunc("/oauth/revoke", corsPreflight(postOnly(s.limit(s.tokenRate, s.handleOAuthRevoke))))
	mux.HandleFunc("POST /api/oauth/authorize/check", s.requireAuth(sessionOnly(s.handleOAuthAuthorizeCheck)))
	mux.HandleFunc("POST /api/oauth/authorize", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleOAuthAuthorize))))
	mux.HandleFunc("GET /api/oauth/grants", s.requireAuth(sessionOnly(s.handleListOAuthGrants)))
	mux.HandleFunc("DELETE /api/oauth/grants/{id}", s.requireAuth(sessionOnly(s.handleDeleteOAuthGrant)))

	mux.HandleFunc("GET /api/git-sources", s.requireAuth(s.withGit(s.handleListGitSources)))
	mux.HandleFunc("POST /api/git-sources/gitlab", s.requireAuth(s.withGit(s.handleAddGitLab)))
	mux.HandleFunc("POST /api/git-sources/deploy-key", s.requireAuth(s.withGit(s.handleAddDeployKey)))
	mux.HandleFunc("POST /api/git-sources/github", s.requireAuth(s.withGit(s.handleStartGitHub)))
	mux.HandleFunc("GET "+gitsource.CallbackPath, s.requireAuth(s.withGit(s.handleGitHubCallback)))
	mux.HandleFunc("PUT /api/git-sources/{id}/gitlab", s.requireAuth(adminOnly(s.withGit(s.handleUpdateGitLab))))
	mux.HandleFunc("DELETE /api/git-sources/{id}", s.requireAuth(s.withGit(s.handleDeleteGitSource)))
	mux.HandleFunc("GET /api/git-sources/{id}/repos", s.requireAuth(s.withGit(s.handleGitSourceRepos)))
	mux.HandleFunc("GET /api/git-sources/{id}/branches", s.requireAuth(s.withGit(s.handleGitSourceBranches)))

	mux.HandleFunc("GET /api/registries", s.requireAuth(s.handleListRegistries))
	mux.HandleFunc("POST /api/registries", s.requireAuth(s.handleAddRegistry))
	mux.HandleFunc("DELETE /api/registries/{id}", s.requireAuth(s.handleDeleteRegistry))
	s.powerDNSRoutes(mux)
	mux.HandleFunc("GET /api/mail/server", s.requireAuth(s.handleGetMailServer))
	mux.HandleFunc("PUT /api/mail/server", s.requireAuth(sessionOnly(serverOwnerOnly(s.handlePutMailServer))))
	mux.HandleFunc("GET /api/mail/server/operation", s.requireAuth(adminOnly(s.handleGetMailOperation)))
	mux.HandleFunc("GET /api/mail/server/operation/log", s.requireAuth(adminOnly(s.handleGetMailOperationLog)))
	mux.HandleFunc("PUT /api/mail/relay", s.requireAuth(sessionOnly(serverOwnerOnly(s.handlePutMailRelay))))
	mux.HandleFunc("DELETE /api/mail/relay", s.requireAuth(sessionOnly(serverOwnerOnly(s.handleDeleteMailRelay))))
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
	mux.HandleFunc("PUT /api/object-store", s.requireAuth(sessionOnly(adminOnly(s.handlePutObjectStore))))
	mux.HandleFunc("GET /api/object-store/buckets", s.requireAuth(s.handleListBuckets))
	mux.HandleFunc("POST /api/object-store/buckets", s.requireAuth(s.handleCreateBucket))
	mux.HandleFunc("DELETE /api/object-store/buckets/{name}", s.requireAuth(s.handleDeleteBucket))
	mux.HandleFunc("GET /api/object-store/keys", s.requireAuth(s.handleListAccessKeys))
	mux.HandleFunc("POST /api/object-store/keys", s.requireAuth(sessionOnly(s.handleCreateAccessKey)))
	mux.HandleFunc("DELETE /api/object-store/keys/{id}", s.requireAuth(s.handleDeleteAccessKey))
	mux.HandleFunc("GET /api/registry/settings", s.requireAuth(s.handleGetRegistrySettings))
	mux.HandleFunc("PUT /api/registry/settings", s.requireAuth(sessionOnly(adminOnly(s.handlePutRegistrySettings))))
	mux.HandleFunc("GET /api/registry/tokens", s.requireAuth(s.handleListRegistryTokens))
	mux.HandleFunc("POST /api/registry/tokens", s.requireAuth(sessionOnly(s.handleCreateRegistryToken)))
	mux.HandleFunc("DELETE /api/registry/tokens/{id}", s.requireAuth(sessionOnly(s.handleDeleteRegistryToken)))
	mux.HandleFunc("GET /api/registry/repositories", s.requireAuth(s.handleListRepositories))
	mux.HandleFunc("DELETE /api/registry/repositories/{repo...}", s.requireAuth(s.handleDeleteRepositoryTag))
	mux.HandleFunc("GET /api/registry/token", s.handleRegistryToken)    // docker's token requests, on the registry's domain
	mux.HandleFunc("POST /api/registry/token", s.handleRegistryToken)   // (the OAuth2 form flow)
	mux.HandleFunc("POST /api/registry/events", s.handleRegistryEvents) // the registry's push reports, with a shared secret
	mux.HandleFunc("POST /api/registry/gc", s.requireAuth(sessionOnly(s.handleRegistryGC)))
	mux.HandleFunc("PUT /api/apps/{id}/push-deploy", s.requireAuth(s.handleSetPushDeploy))
	mux.HandleFunc("GET /api/s3-connections", s.requireAuth(s.handleListS3))
	mux.HandleFunc("POST /api/s3-connections", s.requireAuth(s.handleAddS3))
	mux.HandleFunc("POST /api/s3-connections/{id}/test", s.requireAuth(s.handleTestS3))
	mux.HandleFunc("DELETE /api/s3-connections/{id}", s.requireAuth(s.handleDeleteS3))

	mux.HandleFunc("GET /api/vpcs", s.requireAuth(s.handleVPCs))
	mux.HandleFunc("GET /api/projects", s.requireAuth(s.handleListProjects))
	mux.HandleFunc("GET /api/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("GET /api/changes", s.requireAuth(s.handleChanges))
	mux.HandleFunc("GET /api/metrics/host/history", s.requireAuth(s.handleResourceMetrics(store.MetricHost)))
	mux.HandleFunc("GET /api/database-engines", s.requireAuth(s.handleDatabaseEngines))
	mux.HandleFunc("GET /api/database-operations/active", s.requireAuth(s.handleActiveDatabaseOperations))
	mux.HandleFunc("GET /api/database-operations/{id}", s.requireAuth(s.handleGetDatabaseOperation))
	mux.HandleFunc("GET /api/databases", s.requireAuth(s.handleListDatabases))
	mux.HandleFunc("POST /api/databases", s.requireAuth(s.handleCreateDatabase))
	mux.HandleFunc("GET /api/databases/{id}", s.requireAuth(s.handleGetDatabase))
	mux.HandleFunc("PUT /api/databases/{id}/placement", s.requireAuth(sessionOnly(s.handleDBPlacement)))
	mux.HandleFunc("PUT /api/databases/{id}/sharing", s.requireAuth(sessionOnly(adminOnly(s.handleDatabaseSharing))))
	mux.HandleFunc("PATCH /api/databases/{id}", s.requireAuth(s.handleUpdateDatabase))
	mux.HandleFunc("GET /api/databases/{id}/connection", s.requireAuth(sessionOnly(s.handleDatabaseConnection)))
	mux.HandleFunc("/api/databases/{id}/adminer/", s.requireAuth(sessionOnly(s.handleAdminer)))
	mux.HandleFunc("GET /api/databases/{id}/public", s.requireAuth(s.handleDatabasePublic))
	mux.HandleFunc("PUT /api/databases/{id}/public", s.requireAuth(sessionOnly(s.handleDatabasePublic)))
	mux.HandleFunc("GET /api/databases/{id}/public/certificate", s.requireAuth(s.handleDatabaseCertificate))
	mux.HandleFunc("GET /api/databases/{id}/logs", s.requireAuth(s.handleDatabaseLogs))
	mux.HandleFunc("GET /api/databases/{id}/backup-policies", s.requireAuth(s.handleBackupPolicies))
	mux.HandleFunc("PUT /api/databases/{id}/backup-policies", s.requireAuth(sessionOnly(s.handleBackupPolicies)))
	mux.HandleFunc("GET /api/databases/{id}/backups", s.requireAuth(s.handleDatabaseBackups))
	mux.HandleFunc("POST /api/databases/{id}/backups", s.requireAuth(sessionOnly(s.handleDatabaseBackupAction("backup"))))
	mux.HandleFunc("DELETE /api/databases/{id}/backups/{backup}", s.requireAuth(sessionOnly(s.handleDeleteDatabaseBackup)))
	mux.HandleFunc("GET /api/database-backups/orphaned", s.requireAuth(s.handleOrphanBackups))
	mux.HandleFunc("DELETE /api/database-backups/orphaned/{backup}", s.requireAuth(sessionOnly(s.handleDeleteOrphanBackup)))
	mux.HandleFunc("POST /api/database-backups/orphaned/{backup}/restore", s.requireAuth(sessionOnly(s.handleRestoreOrphanBackup)))
	mux.HandleFunc("POST /api/databases/{id}/restore-instance", s.requireAuth(sessionOnly(s.handleRestoreInstance)))
	mux.HandleFunc("POST /api/databases/{id}/restore", s.requireAuth(sessionOnly(s.handleDatabaseBackupAction("restore"))))
	mux.HandleFunc("GET /api/databases/{id}/catalog", s.requireAuth(s.handleDatabaseCatalog))
	mux.HandleFunc("POST /api/databases/{id}/databases", s.requireAuth(sessionOnly(s.handleDatabaseManage("database_create"))))
	mux.HandleFunc("POST /api/databases/{id}/users", s.requireAuth(sessionOnly(s.handleDatabaseManage("user_create"))))
	mux.HandleFunc("DELETE /api/databases/{id}/databases/{database}", s.requireAuth(sessionOnly(s.handleDatabaseManage("database_delete"))))
	mux.HandleFunc("DELETE /api/databases/{id}/users/{user}", s.requireAuth(sessionOnly(s.handleDatabaseManage("user_delete"))))
	mux.HandleFunc("POST /api/databases/{id}/catalog/sync", s.requireAuth(sessionOnly(s.handleDatabaseManage("catalog_sync"))))
	mux.HandleFunc("POST /api/databases/{id}/users/{user}/password", s.requireAuth(sessionOnly(s.handleDatabaseManage("password_rotate"))))
	mux.HandleFunc("PUT /api/databases/{id}/grants", s.requireAuth(sessionOnly(s.handleDatabaseManage("grant_update"))))
	mux.HandleFunc("GET /api/databases/{id}/users/{user}/connection", s.requireAuth(sessionOnly(s.handleDatabaseUserConnection)))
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
	mux.HandleFunc("GET /api/agents/{id}/terminal", s.requireAuth(sessionOnly(s.handleAgentTerminal)))
	mux.HandleFunc("POST /api/agents/{id}/{action}", s.requireAuth(s.handleAgentAction))
	// Internal LLM proxy called by agent containers (authenticated by per-agent proxy_token).
	mux.HandleFunc("/api/agent-proxy/{id}/{path...}", s.handleAgentProxy)
	// Public, tokenized OAuth callback for remote sign-ins (phone, Telegram, Teams).
	mux.HandleFunc("GET /api/agent-oauth/{token}/callback", s.limit(s.hookRate, s.handleAgentOAuthCallback))
	mux.HandleFunc("POST /api/projects", s.requireAuth(s.handleCreateProject))
	mux.HandleFunc("GET /api/projects/{id}", s.requireAuth(s.handleGetProject))
	mux.HandleFunc("PATCH /api/projects/{id}", s.requireAuth(s.handleUpdateProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.requireAuth(s.handleDeleteProject))
	mux.HandleFunc("PUT /api/projects/{id}/favorite", s.requireAuth(s.handleProjectFavorite))
	mux.HandleFunc("DELETE /api/projects/{id}/favorite", s.requireAuth(s.handleProjectFavorite))
	mux.HandleFunc("GET /api/projects/{id}/network", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleProjectNetwork)))))
	mux.HandleFunc("POST /api/projects/{id}/network", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleProjectNetwork)))))
	mux.HandleFunc("GET /api/projects/{id}/environment", s.requireAuth(s.handleGetProjectEnv))
	mux.HandleFunc("PUT /api/projects/{id}/environment", s.requireAuth(s.handlePutProjectEnv))
	mux.HandleFunc("GET /api/projects/{id}/apps", s.requireAuth(s.handleListApps))
	mux.HandleFunc("GET /api/projects/{id}/databases", s.requireAuth(s.handleProjectDatabases))
	mux.HandleFunc("POST /api/projects/{id}/apps", s.requireAuth(s.handleCreateApp))
	// DELETE, so the rule that keeps maintainers from deleting covers it too.
	mux.HandleFunc("DELETE /api/projects/{id}/apps", s.requireAuth(sessionOnly(s.limit(s.authRate, s.handleDeleteApps))))
	mux.HandleFunc("POST /api/projects/{id}/compose", s.requireAuth(s.handleImportCompose))
	mux.HandleFunc("POST /api/projects/{id}/import/caprover", s.requireAuth(s.handleImportCapRover))
	mux.HandleFunc("POST /api/projects/{id}/import/dokploy", s.requireAuth(s.handleImportDokploy))
	mux.HandleFunc("POST /api/projects/{id}/import/dokploy/database", s.requireAuth(sessionOnly(s.handleCopyDokployDatabase)))
	mux.HandleFunc("GET /api/templates", s.requireAuth(s.handleListTemplates))
	mux.HandleFunc("GET /api/apps/{id}/databases", s.requireAuth(s.handleAppDatabases))
	mux.HandleFunc("POST /api/apps/{id}/database", s.requireAuth(sessionOnly(s.handleConnectDatabase)))
	mux.HandleFunc("POST /api/projects/{id}/templates/{template}", s.requireAuth(s.handleCreateFromTemplate))

	mux.HandleFunc("GET /api/apps/{id}", s.requireAuth(s.handleGetApp))
	mux.HandleFunc("GET /api/apps/problems", s.requireAuth(s.handleAppProblems))
	mux.HandleFunc("PUT /api/apps/{id}/project", s.requireAuth(s.handleMoveApp))
	mux.HandleFunc("GET /api/apps/{id}/managed-copy", s.requireAuth(sessionOnly(s.handleAppDatabaseCopy)))
	mux.HandleFunc("POST /api/apps/{id}/managed-copy", s.requireAuth(sessionOnly(s.handleAppDatabaseCopy)))
	mux.HandleFunc("PUT /api/apps/{id}/vpc", s.requireAuth(s.handleAppVPC))
	mux.HandleFunc("PATCH /api/apps/{id}", s.requireAuth(s.handleUpdateApp))
	mux.HandleFunc("DELETE /api/apps/{id}", s.requireAuth(s.handleDeleteApp))
	mux.HandleFunc("POST /api/apps/{id}/deploy", s.requireAuth(s.handleDeploy))
	mux.HandleFunc("POST /api/apps/{id}/start", s.requireAuth(s.handleAppAction("start")))
	mux.HandleFunc("POST /api/apps/{id}/stop", s.requireAuth(s.handleAppAction("stop")))
	mux.HandleFunc("POST /api/apps/{id}/restart", s.requireAuth(s.handleAppAction("restart")))
	mux.HandleFunc("GET /api/apps/{id}/deployments", s.requireAuth(s.handleListDeployments))
	mux.HandleFunc("GET /api/apps/{id}/logs/stream", s.requireAuth(s.handleAppLogStream))
	mux.HandleFunc("GET /api/apps/{id}/terminal", s.requireAuth(sessionOnly(s.handleTerminal)))
	mux.HandleFunc("GET /api/host/terminal", s.requireAuth(sessionOnly(adminOnly(s.handleHostTerminal))))
	mux.HandleFunc("GET /api/host/terminal/settings", s.requireAuth(sessionOnly(adminOnly(s.handleGetHostTerminalSettings))))
	mux.HandleFunc("PUT /api/host/terminal/settings", s.requireAuth(sessionOnly(adminOnly(s.handlePutHostTerminalSettings))))
	mux.HandleFunc("POST /api/host/terminal/unlock", s.requireAuth(sessionOnly(adminOnly(s.limit(s.authRate, s.handleUnlockHostTerminal)))))
	// Cron jobs are commands on the host: the same people, and never an API token.
	mux.HandleFunc("GET /api/cron-jobs", s.requireAuth(sessionOnly(adminOnly(s.handleListCronJobs))))
	mux.HandleFunc("GET /api/cron-jobs/schedule", s.requireAuth(sessionOnly(adminOnly(s.handleCronSchedule))))
	mux.HandleFunc("POST /api/cron-jobs", s.requireAuth(sessionOnly(adminOnly(s.handleCreateCronJob))))
	mux.HandleFunc("PUT /api/cron-jobs/{id}", s.requireAuth(sessionOnly(adminOnly(s.handleUpdateCronJob))))
	mux.HandleFunc("PUT /api/cron-jobs/{id}/enabled", s.requireAuth(sessionOnly(adminOnly(s.handleEnableCronJob))))
	mux.HandleFunc("DELETE /api/cron-jobs/{id}", s.requireAuth(sessionOnly(adminOnly(s.handleDeleteCronJob))))
	mux.HandleFunc("POST /api/cron-jobs/{id}/run", s.requireAuth(sessionOnly(adminOnly(s.handleRunCronJob))))
	mux.HandleFunc("GET /api/cron-jobs/{id}/runs", s.requireAuth(sessionOnly(adminOnly(s.handleListCronRuns))))
	mux.HandleFunc("GET /api/apps/{id}/routes", s.requireAuth(s.handleAppRoutes))
	mux.HandleFunc("GET /api/notifications/kinds", s.requireAuth(s.handleNotificationKinds))
	mux.HandleFunc("GET /api/notification-channels", s.requireAuth(s.handleListChannels))
	mux.HandleFunc("POST /api/notification-channels", s.requireAuth(sessionOnly(adminOnly(s.handleCreateChannel))))
	mux.HandleFunc("PUT /api/notification-channels/{id}", s.requireAuth(sessionOnly(adminOnly(s.handleUpdateChannel))))
	mux.HandleFunc("DELETE /api/notification-channels/{id}", s.requireAuth(sessionOnly(adminOnly(s.handleDeleteChannel))))
	mux.HandleFunc("POST /api/notification-channels/{id}/test", s.requireAuth(sessionOnly(adminOnly(s.handleTestChannel))))
	mux.HandleFunc("GET /api/alert-rules", s.requireAuth(s.handleListRules))
	mux.HandleFunc("POST /api/alert-rules", s.requireAuth(sessionOnly(s.handleCreateRule)))
	mux.HandleFunc("PUT /api/alert-rules/{id}", s.requireAuth(sessionOnly(s.handleUpdateRule)))
	mux.HandleFunc("DELETE /api/alert-rules/{id}", s.requireAuth(sessionOnly(s.handleDeleteRule)))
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
	mux.HandleFunc("POST /api/hooks/deploy/{token}", s.limit(s.hookRate, s.handleDeployHook))
	mux.HandleFunc("POST /api/hooks/gitlab/{id}", s.limit(s.hookRate, s.handleGitLabHook))
	mux.HandleFunc("POST "+gitsource.WebhookPath, s.limit(s.hookRate, s.handleGitHubAppHook))

	mux.HandleFunc("GET /api/deployments/active", s.requireAuth(s.handleActiveDeployments))
	mux.HandleFunc("GET /api/deployments/{id}", s.requireAuth(s.handleGetDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/cancel", s.requireAuth(s.handleCancelDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/rollback", s.requireAuth(s.handleRollback))
	mux.HandleFunc("GET /api/deployments/{id}/log", s.requireAuth(s.handleDeploymentLog))
	mux.HandleFunc("GET /api/deployments/{id}/log/stream", s.requireAuth(s.handleDeploymentLogStream))
	mux.HandleFunc("PATCH /api/hosts/{hostname}", s.requireAuth(s.handleUpdateHost))
	mux.HandleFunc("DELETE /api/hosts/{hostname}", s.requireAuth(s.handleDeleteHost))
	mux.HandleFunc("GET /api/hosts/{hostname}/dns", s.requireAuth(s.handleHostDNS))
	mux.HandleFunc("GET "+proxy.AskPath, s.handleProxyAsk) // Caddy's on-demand TLS check

	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleListEvents))
	mux.HandleFunc("GET /api/events/search", s.requireAuth(s.handleSearchEvents))
	mux.HandleFunc("GET /api/host/metrics", s.requireAuth(s.handleHostMetrics))
	mux.HandleFunc("POST /api/docker/wireguard/peers", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleWireGuard)))))
	mux.HandleFunc("GET /api/docker/migration", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleMigration)))))
	mux.HandleFunc("POST /api/docker/migration", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleMigration)))))
	mux.HandleFunc("PUT /api/docker/runtime/{id}", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleRuntime)))))
	mux.HandleFunc("GET /api/docker/nodes", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleNodes)))))
	mux.HandleFunc("PUT /api/docker/nodes/{id}/availability", s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handleNodeAvailability)))))
	mux.HandleFunc("GET /api/docker/metrics", s.requireAuth(s.handleDockerMetrics))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	mux.Handle("/", s.spa())

	// Tool calls go through the same routes, but not through the checks meant for
	// browsers (same origin, security headers): they never come from one.
	mux.Handle(mcpPath, s.mcpHandler(s.recoverPanics(s.logRequests(mux))))

	return s.recoverPanics(s.logRequests(securityHeaders(sameOrigin(mux))))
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

// StopStreams ends every open event stream. Call it when the HTTP server starts shutting
// down: a stream never finishes on its own, so it would hold the shutdown until it times out.
func (s *Server) StopStreams() { s.stopOnce.Do(func() { close(s.stop) }) }

// streamContext is the request context, also cancelled by StopStreams.
func (s *Server) streamContext(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
