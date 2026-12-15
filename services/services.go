package services

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/internal/account"
	"app/internal/database"
	"app/internal/deploy"
	"app/internal/dockermetrics"
	"app/internal/executor"
	"app/internal/gitsource"
	"app/internal/hostmetrics"
	"app/internal/mail"
	"app/internal/mcpapi"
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

	backupInputs *sync.Map
	jobsDone     chan struct{}
	cancel       context.CancelFunc
	secrets      *secret.Box
}

func New(env *config.Env, app *laravel.App) Services {
	multiTenant := env.String("DOKYR_MULTI_TENANT", "") == "1"
	// Installer commands must not start a second proxy supervisor or run
	// recovery against a database whose schema is still being created.
	if env.String("APP_ENV", "") == "testing" || (len(os.Args) > 1 && (os.Args[1] == "migrate" || os.Args[1] == "setup:token")) {
		return Services{MultiTenant: multiTenant}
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

	return store.FromConn(conn, func(ctx context.Context) (store.Tx, error) {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return nil, err
		}

		return laravelTx{tx: tx, ctx: ctx}, nil
	}, box)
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
