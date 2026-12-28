// Command panel is the server and its recovery CLI in one binary.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/moby/moby/client"

	"panel/internal/account"
	"panel/internal/agent"
	"panel/internal/api"
	"panel/internal/auth"
	"panel/internal/brand"
	"panel/internal/builder"
	"panel/internal/config"
	"panel/internal/database"
	"panel/internal/deploy"
	"panel/internal/dockermetrics"
	"panel/internal/executor"
	"panel/internal/gitsource"
	"panel/internal/hostcron"
	"panel/internal/hostmetrics"
	"panel/internal/mail"
	containermetrics "panel/internal/metrics"
	"panel/internal/notify"
	"panel/internal/objectstore"
	"panel/internal/powerdns"
	"panel/internal/proxy"
	"panel/internal/registry"
	"panel/internal/secret"
	"panel/internal/selfbackup"
	"panel/internal/store"
	"panel/internal/update"
	"panel/internal/volumebackup"
	"panel/internal/webui"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

// restartRequested: the panel asked to be started again once it has shut down (a restore
// staged from the UI is applied at start).
var restartRequested atomic.Bool

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, brand.Slug+":", err)
		os.Exit(1)
	}
	if restartRequested.Load() {
		// Start again in place: same process id, so Docker and `go run` see no exit.
		if exe, err := os.Executable(); err == nil {
			err = syscall.Exec(exe, os.Args, os.Environ())
			fmt.Fprintln(os.Stderr, brand.Slug+": restart in place:", err)
		}
		os.Exit(1) // the container's restart policy starts the panel again
	}
}

// requestRestart shuts the panel down like a stop signal does, then starts it again.
func requestRestart() {
	restartRequested.Store(true)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func usage() {
	fmt.Fprintf(os.Stderr, `%[1]s %[3]s

Usage:
  %[2]s serve                                        start the panel
  %[2]s setup-token                                  print a new one-time setup link (15 min)
  %[2]s owner create --email E [--password P]        create an owner account
  %[2]s owner reset-password [--email E] [--password P]
                                                     set a new password and sign out all sessions
  %[2]s update [--check] [--yes]                     update the panel to the newest release
  %[2]s restore [--passphrase-file F] FILE           stage a panel backup; it replaces the database
                                                     and key on the next start
  %[2]s version

Environment:
  %[4]sDATA_DIR    data directory (default %[5]s)
  %[4]sADDR        listen address (default :8080)
  %[4]sPUBLIC_URL  base URL used when printing links
  %[4]sDATA_VOLUME Docker volume holding the data dir, when the panel runs in a container
  %[4]sMAX_BUILDS  Git builds that run at once (default 1)
  %[4]sBUILD_CPUS, %[4]sBUILD_MEMORY_MB
                    default CPU and memory all builds share (no cap); changeable in Settings
  %[4]sPROXY_HTTP_PORT, %[4]sPROXY_HTTPS_PORT
                    host ports of the proxy (default 80, 443)
  %[4]sPROXY_ADMIN  how the panel reaches Caddy's admin API: socket (default on Linux) or tcp
`, brand.Name, brand.Slug, version, brand.EnvPrefix(), brand.DataDir())
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("missing command")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg := config.Load()
	if cfg.WeakPasswords { // local development: any length
		account.MinPassword = 1
		selfbackup.MinPassphrase = 1
	}

	switch args[0] {
	case "serve":
		return serve(ctx, cfg)
	case "update":
		return updateCmd(ctx, cfg, args[1:])
	case "db-gate": // run in a database's public-port container, not by people
		return dbGate(ctx)
	case "update-apply": // run by the update helper container, not by people
		return updateApply(ctx, cfg, args[1:])
	case "restore":
		return restore(ctx, cfg, args[1:])
	case "setup-token":
		return withStore(ctx, cfg, func(st *store.Store, acc *account.Service) error {
			return printSetupLink(ctx, cfg, acc)
		})
	case "owner":
		if len(args) < 2 {
			usage()
			return errors.New("owner: missing subcommand (create, reset-password)")
		}
		return owner(ctx, cfg, args[1], args[2:])
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// open prepares the data directory, database (migrated) and encryption key.
func open(ctx context.Context, cfg config.Config, log *slog.Logger) (*store.Store, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("data dir: %w", err)
	}
	// A restore staged with `restore`, or from the panel, replaces the database and key
	// before either opens.
	restored := false
	if aside, err := selfbackup.ApplyPending(cfg.DataDir, cfg.DBPath(), cfg.KeyPath(), cfg.BackupDir()); err != nil {
		return nil, fmt.Errorf("apply staged restore: %w", err)
	} else if aside != "" {
		restored = true
		msg := "restored the panel from a backup; the previous database and key were moved to " + aside
		if log != nil {
			log.Info(msg)
		} else {
			fmt.Fprintln(os.Stderr, msg)
		}
	}
	box, err := secret.LoadOrCreate(cfg.KeyPath())
	if err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.DBPath(), cfg.BackupDir())
	if err != nil {
		return nil, err
	}
	applied, err := st.Migrate(ctx)
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if len(applied) > 0 && log != nil {
		log.Info("migrations applied", "versions", applied)
	}
	sealed, err := st.UseSecrets(ctx, box)
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("encrypt app environments: %w", err)
	}
	if sealed > 0 && log != nil {
		log.Info("app environments encrypted", "apps", sealed)
	}
	if restored { // recorded in the restored database: the one it was asked in is gone
		e := store.Event{Action: "panel.restored", Actor: "system", TargetType: "panel", TargetName: brand.Name}
		if note, ok := selfbackup.TakeRestored(cfg.DataDir); ok {
			e.Actor, e.Detail = note.Actor, note.Backup
			if note.Status != nil { // the restored database does not know the newest backups
				if err := st.SetPanelBackupStatus(ctx, *note.Status); err != nil && log != nil {
					log.Warn("carry the backup status over the restore", "error", err)
				}
			}
		}
		if err := st.AddEvent(ctx, e); err != nil && log != nil {
			log.Warn("record the restore", "error", err)
		}
	}
	return st, nil
}

func withStore(ctx context.Context, cfg config.Config, fn func(*store.Store, *account.Service) error) error {
	st, err := open(ctx, cfg, nil)
	if err != nil {
		return err
	}
	defer st.Close()
	return fn(st, account.New(st))
}

func serve(ctx context.Context, cfg config.Config) error {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	st, err := open(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()
	// Alerts: every recorded event goes through the rules. Set before anything records events.
	notifier := notify.New(ctx, st, log, nil)
	st.SetEventHook(notifier.Handle)
	defer notifier.Wait()
	acc := account.New(st)

	if required, err := acc.SetupRequired(ctx); err != nil {
		return err
	} else if required {
		if err := printSetupLink(ctx, cfg, acc); err != nil {
			return err
		}
	}

	dockerOpts := executor.Options{ProxyContainer: brand.Slug + "-proxy"}
	if inContainer() {
		dockerOpts.PanelContainer, err = os.Hostname()
		if err != nil {
			return err
		}
	}
	ex, err := executor.NewDocker(dockerOpts)
	if err != nil {
		return err
	}
	defer ex.Close()
	if !cfg.Swarm {
		cfg.SwarmReplicas = 0
	}
	connectSwarm := swarmConnector(cfg, ex)
	if err := connectSwarm(ctx); err != nil {
		// The panel must still start, so the owner can sign in and see what is wrong.
		ex.SuspendSwarm(!cfg.Swarm, err)
		log.Error("swarm unavailable; deployments fail until it is back, retrying in the background", "error", err)
	}
	prepareDocker(ctx, ex, st, log)

	// A new secret on every start: the proxy sends it with each request it passes on, and
	// the panel believes the forwarded client address only then.
	proxyToken := auth.NewToken()
	px, err := proxy.New(proxy.Options{
		Executor:      ex,
		Log:           log,
		Name:          brand.Slug + "-proxy",
		Image:         cfg.Proxy.Image,
		Dir:           cfg.ProxyDir(),
		Volume:        cfg.DataVolume,
		VolumePath:    "proxy", // cfg.ProxyDir() relative to the data dir
		HTTPPort:      cfg.Proxy.HTTPPort,
		HTTPSPort:     cfg.Proxy.HTTPSPort,
		Admin:         cfg.Proxy.Admin,
		AdminPort:     cfg.Proxy.AdminPort,
		PanelUpstream: panelUpstream(cfg),
		PanelToken:    proxyToken,
		Source:        proxySource(st, brand.Slug+"-registry:5000", fmt.Sprintf("%s-s3:%d", brand.Slug, objectstore.Port), brand.Slug+"-mail-webmail:80"),
	})
	if err != nil {
		return err
	}
	proxyReady := make(chan struct{}) // deployments resumed after a restart wait for it
	go func() {                       // off the startup path: the first run pulls the Caddy image
		startCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err := px.Start(startCtx)
		cancel()
		close(proxyReady) // even on failure: resumed deploys then fail like any other would
		if err != nil {
			log.Error("proxy not started; retrying in the background", "error", err)
		} else {
			log.Info("proxy ready", "http_port", cfg.Proxy.HTTPPort, "https_port", cfg.Proxy.HTTPSPort, "admin", cfg.Proxy.Admin)
		}
		px.Supervise(ctx, 30*time.Second)
	}()
	go func() { // drop expired sessions hourly
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if n, err := st.DeleteExpiredSessions(ctx); err == nil && n > 0 {
				log.Info("expired sessions removed", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	box, err := secret.LoadOrCreate(cfg.KeyPath())
	if err != nil {
		return err
	}
	git := gitsource.New(st, box)

	// Build limits: the environment gives the defaults, Settings can change them; read at
	// the start of every build.
	buildDefaults := store.BuildLimits{CPUs: cfg.BuildCPUs, MemoryMB: cfg.BuildMemoryMB, Concurrent: max(cfg.MaxBuilds, 1)}
	builds := &builder.Local{
		LimitsFunc: func(ctx context.Context) (builder.Limits, error) {
			l, err := st.GetBuildLimits(ctx, buildDefaults)
			return builder.Limits{CPUs: l.CPUs, MemoryMB: l.MemoryMB}, err
		},
		KnownHosts: filepath.Join(cfg.DataDir, "ssh", "known_hosts"),
	}
	reg, err := registry.New(registry.Options{
		Executor: ex, Store: st, Log: log,
		Name:   brand.Slug + "-registry",
		Image:  cfg.RegistryImage,
		Dir:    filepath.Join(cfg.DataDir, "registry"),
		Volume: cfg.DataVolume, VolumePath: "registry",
		DataVolume:    brand.Slug + "-registry-data",
		PanelUpstream: panelUpstream(cfg),
		Issuer:        brand.Slug,
		PublishPort:   registryPort(cfg),
		HTTPPort:      cfg.Proxy.HTTPPort,
		HTTPSPort:     cfg.Proxy.HTTPSPort,
	})
	if err != nil {
		return err
	}
	go func() { // after the proxy: the registry is served through it
		<-proxyReady
		reg.Supervise(ctx, 30*time.Second)
	}()
	objects, err := objectstore.New(objectstore.Options{
		Executor: ex, Store: st, Log: log,
		Name:        brand.Slug + "-s3",
		Image:       cfg.S3Image,
		DataVolume:  brand.Slug + "-s3-data",
		PublishPort: s3Port(cfg),
	})
	if err != nil {
		return err
	}
	go objects.Supervise(ctx, 30*time.Second)
	mailServer, err := mail.New(mail.Options{
		Executor: ex, Store: st, Log: log,
		Name:             brand.Slug + "-mail",
		Image:            os.Getenv(brand.EnvPrefix() + "MAIL_IMAGE"),
		ConfigVolume:     brand.Slug + "-mail-etc",
		DataVolume:       brand.Slug + "-mail-data",
		ProxyDir:         cfg.ProxyDir(),
		AdminPublishPort: mailAdminPort(),
		HostPorts:        mailHostPorts(os.Getenv(brand.EnvPrefix()+"MAIL_PORTS"), log),
	})
	if err != nil {
		return err
	}
	go mailServer.Supervise(ctx, time.Minute)
	buildLimits, err := st.GetBuildLimits(ctx, buildDefaults)
	if err != nil {
		return err
	}
	workers := &executor.Workers{Manager: ex, Dir: filepath.Join(cfg.DataDir, "workers")}
	defer workers.Close()
	databases := database.New(ctx, st, ex)
	databases.Workers = workers
	deployer := deploy.New(ctx, deploy.Options{Workers: workers, ShareDatabases: databases.ShareWith,
		SwarmReplicas: cfg.SwarmReplicas, Hybrid: ex.Hybrid, SwarmError: ex.SwarmError,
		DataVolume: cfg.DataVolume, MaxBuilds: buildLimits.Concurrent,
		Store: st, Executor: ex, Router: px, Builder: builds, GitAuth: git, DataDir: cfg.DataDir, Log: log,
		Ready: proxyReady, OutsideNetwork: !inContainer(), Registry: reg,
		LocalImages: os.Getenv(brand.EnvPrefix()+"MULTI_TENANT") != "1",
	})
	if r, err := deployer.Recover(ctx); err != nil {
		return err
	} else if r != (deploy.Recovery{}) {
		log.Info("deployments left by the last run picked up", "resumed", r.Resumed, "finished", r.Finished, "failed", r.Failed)
	}
	go deployer.Monitor(ctx, deploy.MonitorInterval)

	apiSrv := api.New(st, acc, log, version, webui.FS())
	apiSrv.SetAuthPublicURL(cfg.PublicURL)
	apiSrv.SetProxyToken(proxyToken)
	if os.Getenv(brand.EnvPrefix()+"MULTI_TENANT") == "1" {
		apiSrv.SetMultiTenant(true)
		log.Info("multi-tenant: the server's own settings, shell and jobs are for platform admins only")
	}
	databases.AppContainer = deployer.RunningContainer
	if !inContainer() {
		databases.AdminerPort = 18081
	}
	configurePublicPorts(databases, cfg, log)
	if err := databases.Recover(ctx); err != nil {
		return err
	}
	if ex.SwarmError() != nil {
		go func() {
			<-proxyReady
			retrySwarm(ctx, 30*time.Second, connectSwarm, func(err error) {
				ex.SuspendSwarm(!cfg.Swarm, err)
			}, log)
			if ctx.Err() != nil {
				return
			}
			log.Info("swarm is back; deployments can run again")
			repairNetworks(ctx, 30*time.Second, ex, databases, px, log)
		}()
	}
	schedulerCtx, stopBackupScheduler := context.WithCancel(ctx)
	defer stopBackupScheduler()
	databases.StartBackupScheduler(schedulerCtx)
	panelBackups := selfbackup.New(st, log, version, cfg.DataDir, cfg.KeyPath())
	go panelBackups.Watch(schedulerCtx)
	apiSrv.SetPanelBackups(panelBackups)
	apiSrv.SetRestart(requestRestart)
	apiSrv.SetOrphans(executor.Orphans{Ex: ex, Known: knownResource(st)})
	// A restart ends the backups in flight: say so instead of leaving them "running".
	if n, err := st.FailRunningVolumeBackups(ctx, "interrupted by a restart of the panel"); err != nil {
		log.Warn("volume backups", "error", err)
	} else if n > 0 {
		log.Warn("volume backups interrupted by the restart", "count", n)
	}
	// The proxy's image is on every server already and has the sh, tar and find the helper needs.
	volumes := volumebackup.New(st, ex, cfg.Proxy.Image, log, volumebackup.OpenS3(st))
	volumes.Workers = workers
	apiSrv.SetVolumeBackups(volumes)
	apiSrv.SetDatabases(databases)
	agents := agent.New(ctx, st, ex, log)
	agents.ProxyBaseURL = "http://" + panelUpstream(cfg) + "/api/agent-proxy"
	agents.PublicURL = func(ctx context.Context) string {
		if domain, ok, err := st.GetSetting(ctx, store.SettingPanelDomain); err == nil && ok && domain != "" {
			return "https://" + domain
		}
		return cfg.PublicURL
	}
	if err := agents.Recover(ctx); err != nil {
		log.Warn("agent recovery", "error", err)
	}
	apiSrv.SetAgents(agents)
	apiSrv.SetMail(mailServer)
	apiSrv.SetPowerDNS(powerdns.New(ex, brand.Slug+"-powerdns", filepath.Join(cfg.DataDir, "powerdns.key")))
	apiSrv.SetBuildDefaults(buildDefaults)
	apiSrv.SetWeakPasswords(cfg.WeakPasswords)
	if cfg.WeakPasswords {
		log.Warn("weak passwords are accepted (" + brand.EnvPrefix() + "WEAK_PASSWORDS): for development only")
	}
	apiSrv.SetRegistryChecker(ex)
	metrics := hostmetrics.New(hostmetrics.Options{DataDir: cfg.DataDir, ProcRoot: os.Getenv(brand.EnvPrefix() + "HOST_PROC"), History: containermetrics.HostHistory(st)})
	go metrics.Run(ctx)
	apiSrv.SetHostMetrics(metrics)
	go notifier.WatchDisk(ctx, metrics.Snapshot, time.Minute)
	go notifier.WatchUsage(ctx, time.Minute)
	apiSrv.SetNotifier(notifier)
	metricsClient, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer metricsClient.Close()
	dockerMetrics := dockermetrics.New(metricsClient)
	go dockerMetrics.Run(ctx)
	apiSrv.SetDockerMetrics(dockerMetrics)
	apiSrv.SetProjectNetworkCleanup(ex.RemoveProjectNetworks)
	apiSrv.SetProjectMigrator(workers, cfg.DataDir)
	if cfg.Swarm {
		apiSrv.SetSwarm(ex, cfg.SwarmReplicas)
	} else {
		apiSrv.SetMigration(ex, cfg.DataDir)
	}
	sampler := containermetrics.New(st, database.MetricsHost{Docker: ex, Databases: databases}, log)
	// A database's public-port gate shares its resource ID; only the engine container counts.
	sampler.Include = func(c executor.Container) bool {
		return c.Kind != executor.KindDatabase || c.Name == database.ContainerName(c.ResourceID)
	}
	sampler.HostSample = containermetrics.FromHost(metrics.Snapshot)
	go sampler.Run(ctx)
	apiSrv.SetProxy(px)
	apiSrv.SetDeployer(deployer)
	// The helper needs only nsenter. The panel's own image has it; a panel running outside
	// a container (development) borrows the proxy's image, which Docker already has.
	helperImage := func(ctx context.Context) string {
		if databases.GateImage != nil {
			if self, err := databases.GateImage(ctx); err == nil {
				return self
			}
		}
		return cfg.Proxy.Image
	}
	apiSrv.SetWireGuard(func(ctx context.Context, command string) (string, error) {
		var out strings.Builder
		code, err := ex.RunHostCommand(ctx, helperImage(ctx), "", command, &out)
		if err == nil && code != 0 {
			err = fmt.Errorf("host command exited %d", code)
		}
		return out.String(), err
	})
	apiSrv.SetHostTerminal(func(ctx context.Context, user string, cols, rows uint) (executor.Terminal, error) {
		return ex.OpenHostTerminal(ctx, helperImage(ctx), user, cols, rows)
	})
	cronJobs := hostcron.New(ctx, st, log, func(ctx context.Context, user, command string, out io.Writer) (int, error) {
		return ex.RunHostCommand(ctx, helperImage(ctx), user, command, out)
	})
	go cronJobs.Watch(schedulerCtx)
	apiSrv.SetCronJobs(cronJobs)
	apiSrv.SetGitSources(git)
	if err := apiSrv.PrepareFollow(ctx); err != nil {
		log.Error("Git branches are not followed: apps deploy on push by webhook only", "error", err)
	} else {
		go apiSrv.FollowBranches(schedulerCtx, builds, api.FollowInterval)
	}
	go apiSrv.KeepWebhooks(schedulerCtx, time.Minute)
	apiSrv.SetRegistry(reg)
	apiSrv.SetObjectStore(objects)
	if updater := newUpdater(ctx, cfg, st, log); updater != nil {
		updater.Detect(ctx)
		apiSrv.SetUpdater(updater)
		go updater.Run(ctx, time.Hour, func(ctx context.Context) bool {
			v, _, _ := st.GetSetting(ctx, store.SettingUpdateAuto)
			return v == "true"
		})
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	// Open log streams would otherwise hold a graceful shutdown until its timeout.
	srv.RegisterOnShutdown(apiSrv.StopStreams)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info(brand.Slug+" started", "addr", cfg.Addr, "version", version, "data_dir", cfg.DataDir)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	deployer.Wait() // ctx is cancelled: running deployments fail fast and record it
	stopBackupScheduler()
	databases.Wait()
	return err
}

// swarmConnector returns the check that connects the executor to this installation's
// Swarm. It does nothing on a standalone installation. One that is suspended is not
// standalone: a missing overlay file is an error there, not a recovery.
func swarmConnector(cfg config.Config, ex *executor.Docker) func(context.Context) error {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if cfg.Swarm {
			if err := ex.EnableSwarm(ctx); err != nil {
				return fmt.Errorf("enable swarm: %w", err)
			}
			return nil
		}
		id, err := os.ReadFile(filepath.Join(cfg.DataDir, "swarm-overlay"))
		if os.IsNotExist(err) {
			if ex.SwarmError() != nil {
				return errors.New("the swarm-overlay file is missing from the data directory")
			}
			return nil // standalone
		}
		if err != nil {
			return err
		}
		if len(id) == 0 {
			return errors.New("missing hybrid overlay ID")
		}
		if err := ex.RestoreHybrid(ctx, string(id)); err != nil {
			return fmt.Errorf("restore hybrid network: %w", err)
		}
		return nil
	}
}

// repairNetworks reconnects the running containers and the proxy after Swarm came back. It
// tries every interval until both are done, and keeps ex.SwarmRepair current meanwhile.
func repairNetworks(ctx context.Context, interval time.Duration, ex interface {
	ReattachOverlay(context.Context) error
	SetSwarmRepair(error)
}, databases interface {
	Reconcile(context.Context) error
}, px interface {
	Start(context.Context) error
	StartError() error
}, log *slog.Logger) {
	try := func(ctx context.Context, proxy func() error) error {
		err := ex.ReattachOverlay(ctx)
		if err != nil {
			err = fmt.Errorf("reconnect containers: %w", err)
		}
		err = errors.Join(err, databases.Reconcile(ctx))
		if err = errors.Join(err, proxy()); ctx.Err() == nil {
			ex.SetSwarmRepair(err)
		}
		return err
	}
	// Start reconnects the proxy to the project networks and loads its configuration.
	err := try(ctx, func() error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return px.Start(ctx)
	})
	if err != nil && ctx.Err() == nil {
		log.Error("networks not repaired after swarm recovery; retrying in the background", "error", err)
		// The proxy's Supervise starts it again; here only its result is read.
		retry(ctx, interval, func(ctx context.Context) error { return try(ctx, px.StartError) }, func(err error) {
			log.Error("networks still not repaired", "error", err)
		})
	}
	if ctx.Err() == nil {
		log.Info("containers and proxy are back on their networks")
	}
}

// retrySwarm calls connect every interval until it succeeds or ctx ends. failed gets each
// problem, so what the owner reads is the current one.
func retrySwarm(ctx context.Context, interval time.Duration, connect func(context.Context) error, failed func(error), log *slog.Logger) {
	retry(ctx, interval, func(ctx context.Context) error {
		err := connect(ctx)
		if err != nil && ctx.Err() == nil {
			failed(err)
		}
		return err
	}, func(err error) { log.Error("swarm still unavailable", "error", err) })
}

// retry calls do every interval until it succeeds or ctx ends. changed gets an error that
// differs from the one before: a repeated one is not worth another log line.
func retry(ctx context.Context, interval time.Duration, do func(context.Context) error, changed func(error)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := do(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		if err.Error() != last {
			last = err.Error()
			changed(err)
		}
	}
}

// prepareDocker makes sure the shared network exists and takes stock of the containers the
// panel already manages. A missing daemon is logged, not fatal: the panel must still start
// so the owner can sign in and see what is wrong.
func prepareDocker(ctx context.Context, ex *executor.Docker, st *store.Store, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := ex.Ping(ctx); err != nil {
		log.Warn("docker unavailable; deploys will fail until it is reachable", "error", err)
		return
	}
	if err := ex.EnsureNetwork(ctx); err != nil {
		log.Error("docker network", "network", ex.Network(), "error", err)
		return
	}
	known := knownResource(st)
	report, err := executor.Reconcile(ctx, ex, func(kind executor.Kind, id string) bool { return known(ctx, kind, id) })
	if err != nil {
		log.Error("docker reconcile", "error", err)
		return
	}
	log.Info("docker ready", "network", ex.Network(), "adopted", len(report.Adopted), "orphans", len(report.Orphans))
	for _, c := range report.Orphans {
		log.Warn("orphan container", "name", c.Name, "id", c.ID[:min(12, len(c.ID))], "kind", c.Kind, "resource", c.ResourceID, "state", c.State)
	}
}

// knownResource reports whether the database knows the resource a managed container
// belongs to. A database that cannot answer counts as knowing it: a container is never
// called an orphan, and so offered for removal, because of a failed query.
func knownResource(st *store.Store) func(ctx context.Context, kind executor.Kind, id string) bool {
	return func(ctx context.Context, kind executor.Kind, id string) bool {
		switch kind {
		case executor.KindApp:
			ok, err := st.AppExists(ctx, id)
			return ok || err != nil
		case executor.KindDatabase:
			_, err := st.GetDBInstance(ctx, id)
			return err == nil || !errors.Is(err, store.ErrNotFound)
		case executor.KindAgent:
			_, err := st.GetAgentInstance(ctx, id)
			return err == nil || !errors.Is(err, store.ErrNotFound)
		}
		return proxy.IsProxy(kind, id) || registry.IsRegistry(kind, id) || objectstore.IsObjectStore(kind, id) || mail.IsMail(kind, id) || (kind == executor.KindService && id == powerdns.Resource)
	}
}

// proxySource reads the routing state from the database: the panel's own domain and one
// site per project domain with its path routes, and the built-in registry when on.
func proxySource(st *store.Store, registryUpstream, s3Upstream, webmailUpstream string) func(context.Context) (proxy.Config, error) {
	return func(ctx context.Context) (proxy.Config, error) {
		domain, _, err := st.GetSetting(ctx, store.SettingPanelDomain)
		if err != nil {
			return proxy.Config{}, err
		}
		email, _, err := st.GetSetting(ctx, store.SettingACMEEmail)
		if err != nil {
			return proxy.Config{}, err
		}
		sites, err := st.ProxySites(ctx)
		if err != nil {
			return proxy.Config{}, err
		}
		panelTLS, _, err := st.GetSetting(ctx, store.SettingPanelTLS)
		if err != nil {
			return proxy.Config{}, err
		}
		ipOff, _, err := st.GetSetting(ctx, store.SettingPanelIPOff)
		if err != nil {
			return proxy.Config{}, err
		}
		cfg := proxy.Config{
			PanelDomain:     domain,
			PanelHTTPOnly:   panelTLS == store.TLSHTTPOnly,
			PanelDomainOnly: ipOff == "true",
			ACMEEmail:       email,
		}
		for _, site := range sites {
			ps := proxy.Site{Host: site.Host, HTTPOnly: site.HTTPOnly, RedirectTo: site.RedirectTo}
			for _, p := range site.Paths {
				path := proxy.Path{ID: p.RouteID, AppID: p.AppID, Prefix: p.Path, Strip: p.Strip}
				if p.Upstream != "" {
					path.Upstreams = []string{p.Upstream}
				}
				ps.Paths = append(ps.Paths, path)
			}
			cfg.Sites = append(cfg.Sites, ps)
		}
		// The built-in registry, on its own domain; its token endpoint is the panel's.
		if rs, err := st.GetRegistrySettings(ctx); err != nil {
			return proxy.Config{}, err
		} else if rs.Enabled && rs.Domain != "" {
			route := proxy.Route{ID: "registry", Hosts: []string{rs.Domain},
				Upstreams: []string{registryUpstream}, PanelPaths: []string{registry.TokenPath}}
			if rs.TLSMode == store.TLSHTTPOnly {
				route.HTTPOnly = []string{rs.Domain}
			}
			cfg.Routes = append(cfg.Routes, route)
		}
		// The built-in S3 storage, when it has a domain of its own.
		if obs, err := st.GetObjectStoreSettings(ctx); err != nil {
			return proxy.Config{}, err
		} else if obs.Enabled && obs.Domain != "" {
			route := proxy.Route{ID: "object-store", Hosts: []string{obs.Domain}, Upstreams: []string{s3Upstream}}
			if obs.TLSMode == store.TLSHTTPOnly {
				route.HTTPOnly = []string{obs.Domain}
			}
			cfg.Routes = append(cfg.Routes, route)
		}
		// The mail server's hostname: routed so the proxy holds its certificate, which the
		// mail server reads; nothing is served there (503).
		if ms, err := st.GetMailServer(ctx); err != nil {
			return proxy.Config{}, err
		} else if ms.Enabled && ms.Hostname != "" && ms.Webmail {
			// With the webmail: Roundcube at /webmail, and at / too so the bare name opens it.
			up := []string{webmailUpstream} // the mail container's name + "-webmail"
			// Listed first: a project domain on the same name must not take it over.
			cfg.Sites = append([]proxy.Site{{Host: ms.Hostname, Paths: []proxy.Path{
				{ID: "webmail", Prefix: mail.WebmailPath, Strip: true, Upstreams: up},
				{ID: "webmail-root", Prefix: "/", Upstreams: up},
			}}}, cfg.Sites...)
		} else if ms.Enabled && ms.Hostname != "" {
			cfg.Routes = append(cfg.Routes, proxy.Route{ID: "mail", Hosts: []string{ms.Hostname}})
		}
		cfg.Sites = append(cfg.Sites, retiredPanelSites(ctx, st, cfg)...)
		return cfg, nil
	}
}

// retiredPanelSites answers 404 on the hostnames the panel used to have when a wildcard
// route would otherwise serve them. Browsers that signed in on such a name still send its
// session cookie there, and a "*" route made before the panel moved is not checked again
// when it does. An exact hostname is matched ahead of a wildcard, so a site without paths
// takes the name back; a route an admin made for that exact name is left alone,
// and so is a name the panel or a built-in service has again.
func retiredPanelSites(ctx context.Context, st *store.Store, cfg proxy.Config) []proxy.Site {
	raw, _, err := st.GetSetting(ctx, store.SettingPanelRetired)
	if err != nil || raw == "" {
		return nil
	}
	var retired []string
	if json.Unmarshal([]byte(raw), &retired) != nil {
		return nil
	}
	return retiredSites(retired, cfg)
}

func retiredSites(retired []string, cfg proxy.Config) []proxy.Site {
	byHost := map[string]proxy.Site{}
	for _, s := range cfg.Sites {
		byHost[strings.ToLower(s.Host)] = s
	}
	// The panel's own name and the built-in services' names are served already.
	taken := map[string]bool{strings.ToLower(cfg.PanelDomain): true}
	for _, r := range cfg.Routes {
		for _, h := range r.Hosts {
			taken[strings.ToLower(h)] = true
		}
	}
	var out []proxy.Site
	for _, host := range retired {
		host = strings.ToLower(host)
		_, parent, ok := strings.Cut(host, ".")
		if !ok || taken[host] {
			continue
		}
		if _, routed := byHost[host]; routed {
			continue
		}
		if wild, covered := byHost["*."+parent]; covered {
			out = append(out, proxy.Site{Host: host, HTTPOnly: wild.HTTPOnly})
			byHost[host] = out[len(out)-1]
		}
	}
	return out
}

// panelUpstream is the address Caddy uses to reach the panel. In its container the panel
// is on the shared network under the product slug; run straight on a host (development)
// it is reached through the Docker host gateway.
func panelUpstream(cfg config.Config) string {
	if cfg.Proxy.PanelUpstream != "" {
		return cfg.Proxy.PanelUpstream
	}
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || port == "" {
		port = "8080"
	}
	if inContainer() {
		return net.JoinHostPort(brand.Slug, port)
	}
	return net.JoinHostPort("host.docker.internal", port)
}

// inContainer reports whether the panel runs in a Docker container, so on the apps'
// network; run straight on a host it is development.
func inContainer() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

func printSetupLink(ctx context.Context, cfg config.Config, acc *account.Service) error {
	token, expires, err := acc.IssueSetupToken(ctx)
	if err != nil {
		return err
	}
	base := strings.TrimRight(cfg.PublicURL, "/")
	if base == "" {
		base = "http://<server-ip>"
	}
	fmt.Printf("\n  Finish setting up %s:\n\n    %s/setup?token=%s\n\n  The link is valid until %s (15 minutes) and works once.\n\n",
		brand.Name, base, token, expires.Local().Format("15:04:05"))
	return nil
}

func owner(ctx context.Context, cfg config.Config, sub string, args []string) error {
	fs := flag.NewFlagSet("owner "+sub, flag.ContinueOnError)
	email := fs.String("email", "", "owner email")
	password := fs.String("password", "", "password (read from stdin when omitted)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if sub != "create" && sub != "reset-password" {
		return fmt.Errorf("owner: unknown subcommand %q (create, reset-password)", sub)
	}
	if sub == "create" && *email == "" {
		return errors.New("owner create: --email is required")
	}
	if *password == "" {
		fmt.Fprint(os.Stderr, "Password (input is visible): ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no password given")
		}
		*password = strings.TrimRight(line, "\r\n")
	}
	return withStore(ctx, cfg, func(st *store.Store, acc *account.Service) error {
		if sub == "create" {
			u, err := acc.CreateOwner(ctx, *email, *password)
			if err != nil {
				return err
			}
			fmt.Printf("Owner %s created.\n", u.Email)
			return nil
		}
		u, err := acc.ResetPassword(ctx, *email, *password)
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("no matching owner account")
		}
		if err != nil {
			return err
		}
		fmt.Printf("Password updated for %s; all sessions signed out.\n", u.Email)
		return nil
	})
}

// newUpdater sets up self-updates. Without a Docker client it returns nil and the UI says
// updates are unavailable.
func newUpdater(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger) *update.Service {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		log.Warn("self-update disabled", "error", err)
		return nil
	}
	return update.New(update.Options{
		Docker:  cli,
		DataDir: cfg.DataDir,
		Version: version,
		Log:     log,
		Busy: func(ctx context.Context) (bool, error) {
			n, err := st.CountActiveDeployments(ctx)
			return n > 0, err
		},
		OnResult: func(r update.Result) { recordUpdateResult(ctx, r, st, log) },
	})
}

// recordUpdateResult turns a helper result into an activity event, once per result
// (remembered across restarts in a setting).
func recordUpdateResult(ctx context.Context, r update.Result, st *store.Store, log *slog.Logger) {
	stamp := r.FinishedAt.UTC().Format(time.RFC3339Nano)
	if seen, _, _ := st.GetSetting(ctx, store.SettingUpdateSeen); seen == stamp {
		return
	}
	action, detail := "panel.updated", r.From+" → "+r.To
	if !r.OK {
		action, detail = "panel.update_failed", r.Error
	}
	if err := st.AddEvent(ctx, store.Event{Actor: "system", Action: action, TargetType: "panel", TargetName: r.To, Detail: detail}); err != nil {
		log.Error("record update event", "error", err)
		return
	}
	_ = st.SetSetting(ctx, store.SettingUpdateSeen, stamp)
}

// updateCmd is `update` on the command line: the same check and swap as Settings → Updates,
// for a panel reached over SSH. It runs inside the panel's container (the host wrapper
// execs into it), so the panel stops a moment after the helper starts, and so does this.
func updateCmd(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "only report whether an update is available")
	yes := fs.Bool("yes", false, "update without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return withStore(ctx, cfg, func(st *store.Store, _ *account.Service) error {
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		u := newUpdater(ctx, cfg, st, log)
		if u == nil {
			return errors.New("updates need the Docker socket, which this process cannot reach")
		}
		fmt.Println("Checking for updates…")
		info := u.Check(ctx)
		fmt.Printf("Running   %s (%s)\n", info.Version, orDash(info.Image))
		switch {
		case !info.Supported:
			return errors.New("updates are not supported here: " + info.Reason)
		case info.Error != "":
			return errors.New(info.Error)
		case !info.Available:
			fmt.Println("Up to date.")
			return nil
		}
		fmt.Printf("Available %s (%s)\n", info.Latest, info.LatestImage)
		if *checkOnly {
			return nil
		}
		if !*yes {
			fmt.Print("Update now? The panel restarts; deployed apps keep running. [y/N] ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Println("Not updated.")
				return nil
			}
		}
		fmt.Printf("Pulling %s…\n", info.LatestImage)
		if err := u.Apply(ctx); err != nil {
			return err
		}
		_ = st.AddEvent(ctx, store.Event{Actor: "cli", Action: "panel.update", TargetType: "panel",
			TargetName: info.Latest, Detail: info.Image + " → " + info.LatestImage})
		fmt.Printf("The update helper is swapping the panel to %s; this session ends when the panel stops.\n"+
			"Follow it with: docker logs -f %s-updater\nThen check with: %s version\n", info.Latest, brand.Slug, brand.Slug)
		return nil
	})
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// updateApply is the helper's side of an update: swap the panel container.
func updateApply(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("update-apply", flag.ContinueOnError)
	target := fs.String("container", "", "panel container id")
	image := fs.String("image", "", "new image")
	from := fs.String("from", "", "current image")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *target == "" || *image == "" {
		return errors.New("update-apply needs --container and --image")
	}
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer cli.Close()
	f, err := os.OpenFile(update.LogPath(cfg.DataDir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// The helper must outlive the panel it stops, so it ignores the signal context's
	// cancellation from a stray stop and bounds itself instead.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	return update.Swap(ctx, update.SwapOptions{
		Docker: cli, DataDir: cfg.DataDir, Container: *target, Image: *image, From: *from,
		Out: io.MultiWriter(f, os.Stdout),
	})
}

// registryPort is where the built-in registry is published on 127.0.0.1 for a panel that
// runs on the host (development) and cannot reach it on the Docker network; 0 in a container.
func registryPort(cfg config.Config) int {
	if cfg.RegistryPort > 0 {
		return cfg.RegistryPort
	}
	if inContainer() {
		return 0
	}
	return 5005
}

// s3Port is where the built-in S3 storage is published on 127.0.0.1 for a panel on the
// host (development); 0 in a container.
// mailAdminPort publishes the mail server's admin API on the host for a panel that runs
// there (development); in a container the panel reaches it on the shared network.
func mailAdminPort() int {
	if inContainer() {
		return 0
	}
	return 9082
}

// mailHostPorts reads <PREFIX>MAIL_PORTS, "25:2525,587:2587": mail ports published on other
// host ports (development, or a host whose port 25 is taken).
func mailHostPorts(spec string, log *slog.Logger) map[int]int {
	out := map[int]int{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		c, h, ok := strings.Cut(pair, ":")
		cp, err1 := strconv.Atoi(c)
		hp, err2 := strconv.Atoi(h)
		if !ok || err1 != nil || err2 != nil || hp < 1 || hp > 65535 {
			log.Warn("ignored mail port mapping", "value", pair)
			continue
		}
		out[cp] = hp
	}
	return out
}

func s3Port(cfg config.Config) int {
	if cfg.S3Port > 0 {
		return cfg.S3Port
	}
	if inContainer() {
		return 0
	}
	return 9006
}

// configurePublicPorts sets what database public ports need: the gate image (the
// panel's own image, or <PREFIX>GATE_IMAGE for development), the host clients use,
// and the ports the panel itself occupies.
func configurePublicPorts(databases *database.Service, cfg config.Config, log *slog.Logger) {
	if image := os.Getenv(brand.EnvPrefix() + "GATE_IMAGE"); image != "" {
		databases.GateImage = func(context.Context) (string, error) { return image, nil }
	} else if cli, err := client.New(client.FromEnv); err == nil {
		self := update.New(update.Options{Docker: cli, Version: version, Log: log})
		databases.GateImage = self.SelfImage
	}
	if u, err := url.Parse(cfg.PublicURL); err == nil {
		databases.PublicHost = u.Hostname()
	}
	reserved := []int{cfg.Proxy.HTTPPort, cfg.Proxy.HTTPSPort, 8080, 18081}
	if _, p, err := net.SplitHostPort(cfg.Addr); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			reserved = append(reserved, n)
		}
	}
	if p := registryPort(cfg); p > 0 {
		reserved = append(reserved, p)
	}
	if p := s3Port(cfg); p > 0 {
		reserved = append(reserved, p)
	}
	databases.ReservedPorts = reserved
}
