package services

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/internal/account"
	"app/internal/agent"
	"app/internal/database"
	"app/internal/deploy"
	"app/internal/dockermetrics"
	"app/internal/executor"
	"app/internal/gitsource"
	"app/internal/hostmetrics"
	"app/internal/mail"
	"app/internal/mcpapi"
	"app/internal/notify"
	"app/internal/objectstore"
	"app/internal/powerdns"
	"app/internal/proxy"
	"app/internal/registry"
	"app/internal/secret"
	"app/internal/selfbackup"
	"app/internal/store"
	"app/internal/update"
	"app/internal/volumebackup"
)

// Updater keeps the panel itself up to date (internal/update).
type Updater interface {
	Info() update.Info
	Check(ctx context.Context) update.Info
	Apply(ctx context.Context) error
}

type Services struct {
	SettingsAPI       *mcpapi.Server
	MCP               http.Handler
	MCPPublicURL      string
	HostTerminalImage string
	RoutePorts        RoutePorts
	Executor          *executor.Docker
	Proxy             *proxy.Manager
	Deployer          *deploy.Service
	Workers           *executor.Workers
	Agents            *agent.Service
	Databases         *database.Service
	GitSources        *gitsource.Service
	Registry          *registry.Service
	ObjectStore       *objectstore.Service
	Mail              *mail.Server
	PowerDNS          *powerdns.Server
	Updater           Updater
	HostMetrics       *hostmetrics.Collector
	DockerStats       *dockermetrics.Collector
	MultiTenant       bool
	PanelBackups      *selfbackup.Service
	VolumeBackups     *volumebackup.Service

	swarm         bool // the whole installation runs on Swarm
	swarmReplicas int
	dataDir       string
	helperImage   string

	firing       notify.Firing
	backupInputs *sync.Map
	jobsDone     chan struct{}
	cancel       context.CancelFunc
	secrets      *secret.Box
}

func New(env *config.Env, app *laravel.App) Services {
	multiTenant := env.String("DOKYR_MULTI_TENANT", "") == "1"
	if env.String("APP_ENV", "") == "testing" {
		return Services{MultiTenant: multiTenant}
	}
	if command := commandName(os.Args[1:]); command != "serve" {
		return commandServices(env, app, command, multiTenant)
	}
	svc := bootRuntime(env, app)
	svc.MultiTenant = multiTenant
	cfg := PanelConfig(env)
	st := storeWithSecrets(app.Context(context.Background()), svc.secrets)
	if !multiTenant && svc.Executor != nil {
		svc.HostTerminalImage = cfg.Proxy.Image
	}
	svc.MCPPublicURL = env.String("APP_URL", "")
	svc.SettingsAPI = svc.PanelAPI(st, svc.MCPPublicURL, store.BuildLimits{CPUs: cfg.BuildCPUs, MemoryMB: cfg.BuildMemoryMB, Concurrent: cfg.MaxBuilds})
	svc.MCP = svc.SettingsAPI.Handler()
	return svc
}

// commandServices are what a console command or a queue worker gets: the store and its key.
// They run next to the serving panel, whose deployments a second set of engines would take
// for interrupted ones.
func commandServices(env *config.Env, app *laravel.App, command string, multiTenant bool) Services {
	cfg := PanelConfig(env)
	svc := Services{MultiTenant: multiTenant}
	// The serving panel creates the key: before its first start there is nothing to decrypt.
	if _, err := os.Stat(cfg.KeyPath()); err == nil {
		if svc.secrets, err = secret.LoadOrCreate(cfg.KeyPath()); err != nil {
			slog.Warn("secret key unavailable", "path", cfg.KeyPath(), "error", err)
		}
	}
	if command == "update" {
		ctx := app.Context(context.Background())
		if updater := newUpdater(ctx, cfg, storeWithSecrets(ctx, svc.secrets), slog.New(slog.DiscardHandler)); updater != nil {
			svc.Updater = updater
		}
	}
	return svc
}

// commandName is the command Laravel runs for args. As in the framework, it may follow the
// options every command has, and without one Laravel serves.
func commandName(args []string) string {
	if slices.ContainsFunc(args, func(arg string) bool { return slices.Contains([]string{"-h", "-help", "--help"}, arg) }) {
		return "help"
	}
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
		option, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if !slices.Contains([]string{"q", "quiet", "v", "vv", "vvv", "verbose", "n", "no-interaction"}, option) {
			break
		}
	}
	return "serve"
}

func (s *Services) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	if s.jobsDone != nil {
		<-s.jobsDone
	}
	if s.Deployer != nil {
		s.Deployer.Wait()
	}
	if s.Databases != nil {
		s.Databases.Wait()
	}
	if s.Workers != nil {
		s.Workers.Close()
	}
	if s.Executor != nil {
		return s.Executor.Close()
	}
	return nil
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// Store is the panel's store on the request's database connection, so its queries join
// any transaction Laravel is in (a test's, for one) and see the same rows.
func Store(ctx context.Context) *store.Store {
	return storeWithSecrets(ctx, From(ctx).secrets)
}

func storeWithSecrets(ctx context.Context, box *secret.Box) *store.Store {
	conn := db.From(ctx)

	st := store.FromConn(conn, func(ctx context.Context) (store.Tx, error) {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return nil, err
		}

		return laravelTx{tx: tx, ctx: ctx}, nil
	}, box)
	st.SetEventHook(sendAlerts(ctx, box))

	return st
}

// laravelTx gives a Laravel transaction the Commit and Rollback of *sql.Tx.
type laravelTx struct {
	tx  *db.DB
	ctx context.Context
}

func (t laravelTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, args...)
}

func (t laravelTx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, query)
}

func (t laravelTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

func (t laravelTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

func (t laravelTx) Commit() error   { return t.tx.Commit(t.ctx) }
func (t laravelTx) Rollback() error { return t.tx.Rollback(t.ctx) }

func Accounts(ctx context.Context) *account.Service {
	return account.New(Store(ctx))
}
