package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/moby/moby/client"
	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/internal/agent"
	"app/internal/auth"
	"app/internal/brand"
	"app/internal/builder"
	panelconfig "app/internal/config"
	"app/internal/database"
	"app/internal/deploy"
	"app/internal/dockermetrics"
	"app/internal/executor"
	"app/internal/gitsource"
	"app/internal/hostcron"
	"app/internal/hostmetrics"
	"app/internal/mail"
	"app/internal/metrics"
	"app/internal/objectstore"
	"app/internal/powerdns"
	"app/internal/proxy"
	"app/internal/registry"
	"app/internal/secret"
	"app/internal/selfbackup"
	"app/internal/store"
	"app/internal/volumebackup"
)

func PanelConfig(env *config.Env) panelconfig.Config {
	cfg := panelconfig.Load()
	if env.Bool(brand.EnvPrefix()+"SWARM", false) {
		cfg.Swarm = true
		cfg.SwarmReplicas = max(1, env.Int(brand.EnvPrefix()+"SWARM_REPLICAS", 1))
	}

	// In local dev (outside Docker), keep panel state under storage/panel and proxy off 80/443
	// unless explicitly overridden, so it doesn't collide with local Herd/Valet servers.
	if os.Getenv(brand.EnvPrefix()+"DATA_DIR") == "" && env.String("APP_ENV", "local") != "production" {
		if wd, err := os.Getwd(); err == nil {
			cfg.DataDir = filepath.Join(wd, "storage", "panel")
		}
	}
	return cfg
}

// bootRuntime starts the engines: the proxy, the schedulers, the samplers and the recovery of
// interrupted work. One process may do so per installation, the one that serves HTTP.
func bootRuntime(env *config.Env, app *laravel.App) Services {
	log := slog.Default()
	cfg := PanelConfig(env)
	proxyName := brand.Slug + "-proxy"
	if !inContainer() && env.String("APP_ENV", "local") == "local" {
		// The original compose stack supervises dokyr-proxy on 8880/8443.
		proxyName += "-local"
		cfg.Proxy.HTTPPort = env.Int(brand.EnvPrefix()+"PROXY_HTTP_PORT", 8881)
		cfg.Proxy.HTTPSPort = env.Int(brand.EnvPrefix()+"PROXY_HTTPS_PORT", 8444)
		cfg.Proxy.AdminPort = env.Int(brand.EnvPrefix()+"PROXY_ADMIN_PORT", 2020)
	} else if !inContainer() {
		if os.Getenv(brand.EnvPrefix()+"PROXY_HTTP_PORT") == "" {
			cfg.Proxy.HTTPPort = 8880
		}
		if os.Getenv(brand.EnvPrefix()+"PROXY_HTTPS_PORT") == "" {
			cfg.Proxy.HTTPSPort = 8443
		}
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		log.Warn("panel data dir unavailable; runtime engines disabled", "dir", cfg.DataDir, "error", err)
		return Services{}
	}

	baseCtx, cancel := context.WithCancel(app.Context(context.Background()))
	box, err := secret.LoadOrCreate(cfg.KeyPath())
	if err != nil {
		log.Warn("secret key unavailable", "path", cfg.KeyPath(), "error", err)
	}
	st := storeWithSecrets(baseCtx, box)

	var panelBackups *selfbackup.Service
	if box != nil {
		panelBackups = selfbackup.New(st, log, brand.Version, cfg.DataDir, cfg.KeyPath())
		go panelBackups.Watch(baseCtx)
	}
	dockerOpts := executor.Options{ProxyContainer: proxyName}
	if inContainer() {
		if dockerOpts.PanelContainer, err = os.Hostname(); err != nil {
			log.Warn("panel container name unavailable", "error", err)
		}
	}
	ex, err := executor.NewDocker(dockerOpts)
	if err != nil {
		log.Warn("docker executor unavailable; deploys and databases disabled", "error", err)
		return startPanelJobs(baseCtx, st, env, Services{secrets: box, PanelBackups: panelBackups, cancel: cancel})
	}

	connectSwarm := swarmConnector(cfg, ex)
	if err := connectSwarm(baseCtx); err != nil {
		// The panel must still start, so the owner can sign in and see what is wrong.
		ex.SuspendSwarm(!cfg.Swarm, err)
		log.Error("swarm unavailable; deployments fail until it is back, retrying in the background", "error", err)
	}

	go prepareDocker(baseCtx, ex, st, log)

	if env.String("DOKYR_MULTI_TENANT", "") != "1" {
		cron := hostcron.New(baseCtx, st, log, func(ctx context.Context, user, command string, out io.Writer) (int, error) {
			return ex.RunHostCommand(ctx, cfg.Proxy.Image, user, command, out)
		})
		go cron.Watch(baseCtx)
	}

	var git *gitsource.Service
	if box != nil {
		git = gitsource.New(st, box)
	}

	mailOpts := mail.Options{
		Executor: ex, Store: st, Log: log,
		Name:         brand.Slug + "-mail",
		Image:        os.Getenv(brand.EnvPrefix() + "MAIL_IMAGE"),
		ConfigVolume: brand.Slug + "-mail-etc",
		DataVolume:   brand.Slug + "-mail-data",
		ProxyDir:     cfg.ProxyDir(),
	}
	localPanel := !inContainer() && env.String("APP_ENV", "local") == "local"
	newDNS := powerdns.New
	if localPanel {
		newDNS = powerdns.NewLocal
		mailOpts.Name += "-local"
		mailOpts.ConfigVolume = mailOpts.Name + "-etc"
		mailOpts.DataVolume = mailOpts.Name + "-data"
		mailOpts.AdminPublishPort = env.Int(brand.EnvPrefix()+"MAIL_ADMIN_PORT", 18082)
		mailOpts.HostIP = "127.0.0.1"
		mailOpts.HostPorts = map[int]int{25: 10025, 465: 10465, 587: 10587, 993: 10993}
	}

	registryName := brand.Slug + "-registry"
	storageName := brand.Slug + "-s3"
	if localPanel {
		registryName += "-local"
		storageName += "-local"
		// Herd assigns the native HTTP listener a port on each launch.
		if cfg.Proxy.PanelUpstream == "" && env.String("SERVER_PORT", "") != "" {
			cfg.Proxy.PanelUpstream = net.JoinHostPort("host.docker.internal", env.String("SERVER_PORT", ""))
		}
	}
	proxyToken := auth.NewToken()
	px, err := proxy.New(proxy.Options{
		Executor:      ex,
		Log:           log,
		Name:          proxyName,
		Image:         cfg.Proxy.Image,
		Dir:           cfg.ProxyDir(),
		Volume:        cfg.DataVolume,
		VolumePath:    "proxy",
		HTTPPort:      cfg.Proxy.HTTPPort,
		HTTPSPort:     cfg.Proxy.HTTPSPort,
		Admin:         cfg.Proxy.Admin,
		AdminPort:     cfg.Proxy.AdminPort,
		PanelUpstream: panelUpstream(cfg),
		PanelToken:    proxyToken,
		Source:        proxySource(st, registryName+":5000", fmt.Sprintf("%s:%d", storageName, objectstore.Port), mailOpts.Name+"-webmail:80"),
	})
	if err != nil {
		log.Warn("proxy initialization failed", "error", err)
	}

	proxyReady := make(chan struct{})
	if px != nil {
		go func() {
			startCtx, stop := context.WithTimeout(baseCtx, 5*time.Minute)
			err := px.Start(startCtx)
			stop()
			close(proxyReady)
			if err != nil {
				log.Warn("proxy not started; retrying in background", "error", err)
			}
			px.Supervise(baseCtx, 30*time.Second)
		}()
	} else {
		close(proxyReady)
	}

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
		Name:   registryName,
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
		log.Warn("registry initialization failed", "error", err)
	} else if localPanel && box != nil {
		go reg.Supervise(baseCtx, 30*time.Second)
	}

	objects, err := objectstore.New(objectstore.Options{
		Executor: ex, Store: st, Log: log,
		Name:        storageName,
		Image:       cfg.S3Image,
		DataVolume:  brand.Slug + "-s3-data",
		PublishPort: s3Port(cfg),
	})
	if err != nil {
		log.Warn("object store initialization failed", "error", err)
	} else if localPanel && box != nil {
		go objects.Supervise(baseCtx, 30*time.Second)
	}

	mailServer, err := mail.New(mailOpts)
	if err != nil {
		log.Warn("mail server initialization failed", "error", err)
	} else if localPanel && box != nil {
		go mailServer.Supervise(baseCtx, 30*time.Second)
	}

	workers := &executor.Workers{Manager: ex, Dir: filepath.Join(cfg.DataDir, "workers")}
	deployer := deploy.New(baseCtx, deploy.Options{
		Workers:        workers,
		SwarmReplicas:  cfg.SwarmReplicas,
		Hybrid:         ex.Hybrid,
		SwarmError:     ex.SwarmError,
		DataVolume:     cfg.DataVolume,
		MaxBuilds:      buildDefaults.Concurrent,
		Store:          st,
		Executor:       ex,
		Router:         px,
		Builder:        builds,
		GitAuth:        git,
		DataDir:        cfg.DataDir,
		Log:            log,
		Ready:          proxyReady,
		OutsideNetwork: !inContainer(),
		Registry:       reg,
		LocalImages:    os.Getenv(brand.EnvPrefix()+"MULTI_TENANT") != "1",
	})
	go func() {
		if _, err := deployer.Recover(baseCtx); err != nil {
			log.Warn("recover deployments", "error", err)
		}
		deployer.Monitor(baseCtx, deploy.MonitorInterval)
	}()

	databases := database.New(baseCtx, st, ex)
	databases.Workers = workers
	databases.ProvisionLogDir = filepath.Join(cfg.DataDir, "database-logs")
	if !inContainer() {
		databases.AdminerPort = 18081
	}
	go func() {
		if err := databases.Recover(baseCtx); err != nil {
			log.Warn("recover databases", "error", err)
		}
		databases.StartBackupScheduler(baseCtx)
	}()
	if ex.SwarmError() != nil {
		go func() {
			<-proxyReady
			retrySwarm(baseCtx, 30*time.Second, connectSwarm, func(err error) {
				ex.SuspendSwarm(!cfg.Swarm, err)
			}, log)
			if baseCtx.Err() != nil {
				return
			}
			log.Info("swarm is back; deployments can run again")
			if px != nil {
				repairNetworks(baseCtx, 30*time.Second, ex, databases, px, log)
			}
		}()
	}

	agents := agent.New(baseCtx, st, ex, log)
	agents.ProxyBaseURL = "http://" + panelUpstream(cfg) + "/api/agent-proxy"
	agents.PublicURL = func(ctx context.Context) string {
		if domain, ok, err := st.GetSetting(ctx, store.SettingPanelDomain); err == nil && ok && domain != "" {
			return "https://" + domain
		}
		return env.String("APP_URL", cfg.PublicURL)
	}
	go func() {
		if err := agents.Recover(baseCtx); err != nil {
			log.Warn("agent recovery", "error", err)
		}
	}()

	hostMetrics := hostmetrics.New(hostmetrics.Options{
		DataDir: cfg.DataDir, ProcRoot: os.Getenv(brand.EnvPrefix() + "HOST_PROC"), History: metrics.HostHistory(st),
	})
	hostMetrics.OnSample = func() { store.PanelChanges.Notify("host") }
	go hostMetrics.Run(baseCtx)
	sampler := metrics.New(st, database.MetricsHost{Docker: ex, Databases: databases}, log)
	sampler.Include = func(c executor.Container) bool {
		return c.Kind != executor.KindDatabase || c.Name == database.ContainerName(c.ResourceID)
	}
	sampler.HostSample = metrics.FromHost(hostMetrics.Snapshot)
	go sampler.Run(baseCtx)

	var dockerStats *dockermetrics.Collector
	metricsClient, err := client.New(client.FromEnv)
	if err != nil {
		log.Warn("Docker metrics unavailable", "error", err)
	} else {
		dockerStats = dockermetrics.New(metricsClient)
		dockerStats.OnSample = func() { store.PanelChanges.Notify("docker") }
		go func() {
			defer metricsClient.Close()
			dockerStats.Run(baseCtx)
		}()
	}

	volumes := volumebackup.New(st, ex, cfg.Proxy.Image, log, volumebackup.OpenS3(st))
	volumes.Workers = workers

	return startPanelJobs(baseCtx, st, env, Services{
		Executor:      ex,
		Workers:       workers,
		Agents:        agents,
		swarm:         cfg.Swarm,
		swarmReplicas: cfg.SwarmReplicas,
		dataDir:       cfg.DataDir,
		helperImage:   cfg.Proxy.Image,
		Proxy:         px,
		RoutePorts:    RoutePorts{HTTP: cfg.Proxy.HTTPPort, HTTPS: cfg.Proxy.HTTPSPort},
		Deployer:      deployer,
		Databases:     databases,
		GitSources:    git,
		Registry:      reg,
		ObjectStore:   objects,
		Mail:          mailServer,
		PowerDNS:      newDNS(ex, brand.Slug+"-powerdns", filepath.Join(cfg.DataDir, "powerdns.key")),
		HostMetrics:   hostMetrics,
		DockerStats:   dockerStats,
		PanelBackups:  panelBackups,
		VolumeBackups: volumes,
		secrets:       box,
		cancel:        cancel})
}
func startPanelJobs(ctx context.Context, st *store.Store, env *config.Env, s Services) Services {
	s.MultiTenant = env.String("DOKYR_MULTI_TENANT", "") == "1"
	s.backupInputs = new(sync.Map)
	s.jobsDone = make(chan struct{})
	go s.watchPanelJobs(ctx, st)
	s.startUpdater(ctx, PanelConfig(env), st)
	return s
}

func prepareDocker(ctx context.Context, ex *executor.Docker, st *store.Store, log *slog.Logger) {
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := ex.Ping(pctx); err != nil {
		log.Warn("docker unavailable; deploys will fail until Docker is reachable", "error", err)
		return
	}
	if err := ex.EnsureNetwork(pctx); err != nil {
		log.Error("docker network", "network", ex.Network(), "error", err)
		return
	}
	known := func(kind executor.Kind, id string) bool {
		switch kind {
		case executor.KindApp:
			ok, err := st.AppExists(pctx, id)
			return ok || err != nil
		case executor.KindDatabase:
			_, err := st.GetDBInstance(pctx, id)
			return err == nil || !errors.Is(err, store.ErrNotFound)
		case executor.KindAgent:
			_, err := st.GetAgentInstance(pctx, id)
			return err == nil || !errors.Is(err, store.ErrNotFound)
		}
		return proxy.IsProxy(kind, id) || registry.IsRegistry(kind, id) || objectstore.IsObjectStore(kind, id) || mail.IsMail(kind, id) || (kind == executor.KindService && id == powerdns.Resource)
	}
	if _, err := executor.Reconcile(pctx, ex, known); err != nil {
		log.Error("docker reconcile", "error", err)
	}
}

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
		if rs, err := st.GetRegistrySettings(ctx); err == nil && rs.Enabled && rs.Domain != "" {
			route := proxy.Route{
				ID:         "registry",
				Hosts:      []string{rs.Domain},
				Upstreams:  []string{registryUpstream},
				PanelPaths: []string{registry.TokenPath},
			}
			if rs.TLSMode == store.TLSHTTPOnly {
				route.HTTPOnly = []string{rs.Domain}
			}
			cfg.Routes = append(cfg.Routes, route)
		}
		if obs, err := st.GetObjectStoreSettings(ctx); err == nil && obs.Enabled && obs.Domain != "" {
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
		return cfg, nil
	}
}

func inContainer() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

func panelUpstream(cfg panelconfig.Config) string {
	if cfg.Proxy.PanelUpstream != "" {
		return cfg.Proxy.PanelUpstream
	}
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || port == "" {
		port = "8080"
	}
	if inContainer() {
		return brand.Slug + ":" + port
	}
	return "host.docker.internal:" + port
}

func registryPort(cfg panelconfig.Config) int {
	if cfg.RegistryPort > 0 {
		return cfg.RegistryPort
	}
	if !inContainer() {
		return 5005
	}
	return 0
}

func s3Port(cfg panelconfig.Config) int {
	if cfg.S3Port > 0 {
		return cfg.S3Port
	}
	if !inContainer() {
		return 9006
	}
	return 0
}
