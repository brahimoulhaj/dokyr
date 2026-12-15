package mail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"app/internal/executor"
	"app/internal/store"
)

const (
	resourceID = "mail"
	specLabel  = "mail.spec" // hash of the container spec; a change recreates it
	// AdminPort is Stalwart's HTTP listener: admin API, never published outside.
	AdminPort = 8080
	// Image is the mail server the panel was checked against.
	Image = "stalwartlabs/stalwart:v1.2.4"
)

// Ports are the mail ports published on the server: SMTP (receiving), submission with
// implicit TLS and with STARTTLS, IMAP with TLS.
var Ports = []int{25, 465, 587, 993}

// IsMail reports whether a managed container is the mail server.
func IsMail(kind executor.Kind, id string) bool {
	return kind == executor.KindService && (id == resourceID || id == webmailResourceID)
}

// Options configure the mail server.
type Options struct {
	Executor executor.Executor
	Store    *store.Store
	Log      *slog.Logger
	Name     string // container name; also its host name on the shared network
	Image    string
	// WebmailImage overrides the webmail's image (WebmailImage).
	WebmailImage string
	// Volumes keep the configuration (/etc/stalwart) and the mail (/var/lib/stalwart).
	ConfigVolume, DataVolume string
	// ProxyDir is the proxy's folder, where Caddy keeps the certificate of the mail host.
	ProxyDir string
	// AdminPublishPort publishes the admin API on 127.0.0.1 of the host, for a panel that
	// runs on the host (development) and cannot reach the shared network; 0 = not published.
	AdminPublishPort int
	// HostPorts maps each of Ports to the host port it is published on; missing = the same.
	HostPorts map[int]int
	HostIP    string // Bind address for mail protocols, empty for all interfaces.
}

// Server installs and runs the mail server, and hands out its admin client.
type Server struct {
	opts    Options
	mu      sync.Mutex // serialises Apply
	queueMu sync.Mutex
	tail    chan struct{}
	cl      *Client // the admin client, for the credentials it was made with
	// dkimKept: the domains made before the panel stopped DKIM rotation are fixed, once.
	dkimKept bool
	// forwardSieve is the forward script set on the server last, by this process.
	forwardSieve *string
	// sendLimit is the sending limit set on the server last, by this process.
	sendLimit *int
	ops       operations
}

func New(opts Options) (*Server, error) {
	if opts.Executor == nil || opts.Store == nil || opts.Log == nil || opts.Name == "" || opts.ConfigVolume == "" || opts.DataVolume == "" {
		return nil, errors.New("mail: executor, store, log, name and volumes are required")
	}
	if opts.Image == "" {
		opts.Image = Image
	}
	return &Server{opts: opts}, nil
}

// Host is the server's container name on the shared network.
func (s *Server) Host() string { return s.opts.Name }

func (s *Server) adminURL() string {
	if s.opts.AdminPublishPort > 0 {
		return fmt.Sprintf("http://127.0.0.1:%d", s.opts.AdminPublishPort)
	}
	return fmt.Sprintf("http://%s:%d", s.opts.Name, AdminPort)
}

// ErrNotReady: the mail server is off or not set up yet.
var ErrNotReady = errors.New("the mail server is not installed or not ready yet")

// Client is the admin client of a ready server.
func (s *Server) Client(ctx context.Context) (*Client, error) {
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || cfg.AdminUser == "" {
		return nil, ErrNotReady
	}
	return s.client(cfg.AdminUser, cfg.AdminSecret), nil
}

func (s *Server) client(user, secret string) *Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientLocked(user, secret)
}

func (s *Server) clientLocked(user, secret string) *Client {
	if s.cl == nil || s.cl.User != user || s.cl.Password != secret {
		s.cl = &Client{BaseURL: s.adminURL(), User: user, Password: secret, HTTP: &http.Client{Timeout: 30 * time.Second}}
	}
	return s.cl
}

// Install turns the server on with its hostname; Apply then sets it up.
func (s *Server) Install(ctx context.Context, hostname string) (store.MailServerSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return cfg, err
	}
	if err := configureInstall(&cfg, hostname); err != nil {
		return cfg, err
	}
	return cfg, s.opts.Store.SetMailServer(ctx, cfg)
}

func configureInstall(cfg *store.MailServerSettings, hostname string) error {
	if cfg.AdminUser != "" && cfg.Hostname != hostname {
		return errors.New("the mail server's hostname cannot change after it is installed")
	}
	if cfg.AdminUser == "" {
		cfg.Hostname = hostname // fixed by the first setup
		if cfg.RecoverySecret == "" {
			var err error
			if cfg.RecoverySecret, err = randomSecret(); err != nil {
				return err
			}
		}
		cfg.Status = store.MailInstalling
	}
	cfg.Enabled, cfg.LastError = true, ""
	return nil
}

// Disable stops the server; its volumes, and so the mail, stay.
func (s *Server) Disable(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	cfg.Enabled = false
	return s.opts.Store.SetMailServer(ctx, cfg)
}

func randomSecret() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Apply makes the container match the settings and finishes the setup step by step:
// first start in bootstrap mode, first setup, restart as itself, the submission
// listener, the certificate. Each step is saved, so a failed Apply goes on from there.
func (s *Server) Apply(ctx context.Context) error {
	return s.Run(ctx, "")
}

// Run chooses and completes the operation under the same lock as the settings
// writers. Reconciliation without a requested action still exposes setup retries.
func (s *Server) Run(ctx context.Context, action string) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	if action != "" && (action == ActionDisable) == cfg.Enabled {
		return errors.New("mail action superseded by newer settings")
	}
	if cfg.Enabled && cfg.Status == store.MailInstalling {
		action = ActionInstall
	}
	if action != "" {
		s.begin(action)
		defer func() { s.finish(action, err) }()
	}
	return s.reconcile(ctx, cfg)
}

// Change is one accepted PUT. Omitted settings retain their value at execution.
type Change struct {
	Action, Hostname string
	Webmail          *bool
	HourlyLimit      *int
}

// QueueChange accepts settings in order without waiting on earlier reconciliations.
func (s *Server) QueueChange(change Change, proxy func(context.Context) bool) {
	s.queueMu.Lock()
	previous, done := s.tail, make(chan struct{})
	s.tail = done
	s.queueMu.Unlock()
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.RunChange(ctx, change, proxy); err != nil {
			s.opts.Log.Warn("mail server", "action", change.Action, "error", err)
		}
		store.PanelChanges.Notify("mail")
	}()
}

// RunChange commits the settings and reconciles them under one service lock.
func (s *Server) RunChange(ctx context.Context, change Change, proxy func(context.Context) bool) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	action := change.Action
	if action != ActionDisable && (!cfg.Enabled || cfg.Status == store.MailInstalling) {
		action = ActionEnable
		if cfg.AdminUser == "" || cfg.Status == store.MailInstalling {
			action = ActionInstall
		}
	}
	if action != "" {
		s.begin(action)
		defer func() { s.finish(action, err) }()
	}
	if action == ActionDisable {
		cfg.Enabled = false
	} else {
		if change.Hostname == "" {
			change.Hostname = cfg.Hostname
		}
		if err := configureInstall(&cfg, change.Hostname); err != nil {
			return err
		}
		if change.Webmail != nil {
			if err := configureWebmail(&cfg, *change.Webmail); err != nil {
				return err
			}
		}
		if change.HourlyLimit != nil {
			cfg.HourlyLimit = *change.HourlyLimit
		}
	}
	if err := s.opts.Store.SetMailServer(ctx, cfg); err != nil {
		return err
	}
	proxy(ctx)
	return s.reconcile(ctx, cfg)
}

func (s *Server) reconcile(ctx context.Context, cfg store.MailServerSettings) (err error) {
	err = s.apply(ctx, &cfg)
	if !cfg.Enabled {
		return err
	}
	status, msg := store.MailReady, ""
	switch {
	case err != nil && (cfg.AdminUser == "" || cfg.Status == store.MailInstalling):
		status, msg = store.MailInstalling, err.Error()
	case err != nil:
		status, msg = store.MailFailed, err.Error()
	}
	if status != cfg.Status || msg != cfg.LastError {
		cfg.Status, cfg.LastError = status, msg
		if serr := s.opts.Store.SetMailServer(context.WithoutCancel(ctx), cfg); serr != nil && err == nil {
			err = serr
		}
	}
	return err
}

func (s *Server) save(ctx context.Context, cfg *store.MailServerSettings) error {
	return s.opts.Store.SetMailServer(context.WithoutCancel(ctx), *cfg)
}

func (s *Server) apply(ctx context.Context, cfg *store.MailServerSettings) error {
	ex := s.opts.Executor
	c, err := ex.InspectContainer(ctx, s.opts.Name)
	found := err == nil
	if err != nil && !errors.Is(err, executor.ErrNotFound) {
		return err
	}
	if found && !IsMail(c.Kind, c.ResourceID) {
		return fmt.Errorf("a container named %s exists and is not managed by this panel; remove or rename it", s.opts.Name)
	}
	if !cfg.Enabled {
		if err := s.removeWebmail(ctx); err != nil {
			return err
		}
		if found {
			s.opts.Log.Info("mail server turned off; removing its container (the mail stays in its volumes)")
			s.step("Removing the container %s", s.opts.Name)
			return ex.RemoveContainer(ctx, c.ID, true)
		}
		return nil
	}
	if cfg.Hostname == "" {
		return errors.New("the mail server has no hostname")
	}
	if err := s.ensure(ctx, c, found, s.spec(*cfg)); err != nil {
		return err
	}
	if cfg.AdminUser == "" {
		if err := s.bootstrap(ctx, cfg); err != nil {
			return err
		}
		s.step("Restarting the mail server out of setup mode")
		// Recreated without the recovery admin: it leaves bootstrap mode.
		c, err := ex.InspectContainer(ctx, s.opts.Name)
		if err != nil {
			return err
		}
		if err := s.ensure(ctx, c, true, s.spec(*cfg)); err != nil {
			return err
		}
	}
	cl := s.clientLocked(cfg.AdminUser, cfg.AdminSecret)
	s.step("Waiting for the mail server to answer")
	if err := waitReady(ctx, cl); err != nil {
		return err
	}
	if !cfg.Submission {
		s.step("Opening port 587 for apps that send mail")
		if err := s.addSubmission(ctx, cl); err != nil {
			return err
		}
		cfg.Submission = true
		if err := s.save(ctx, cfg); err != nil {
			return err
		}
		// A new listener starts with the server.
		s.step("Restarting the mail server")
		if err := s.restart(ctx); err != nil {
			return err
		}
		if err := waitReady(ctx, cl); err != nil {
			return err
		}
	}
	s.step("Applying the certificate, relay, forwards and sending limit")
	if err := s.syncCertificate(ctx, cl, cfg); err != nil {
		return err
	}
	if err := s.syncRelay(ctx, cl, cfg); err != nil {
		return err
	}
	if err := s.syncForwardSieve(ctx, cl); err != nil {
		return err
	}
	if err := s.syncSendLimit(ctx, cl, cfg); err != nil {
		return err
	}
	if !s.dkimKept {
		ids, err := cl.DomainIDs(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := cl.KeepDKIM(ctx, id); err != nil {
				return err
			}
		}
		s.dkimKept = true
	}
	return s.applyWebmail(ctx, cfg)
}

// ensure leaves a running container with the wanted spec alone, starts a stopped one and
// replaces one whose spec changed.
func (s *Server) ensure(ctx context.Context, c executor.Container, found bool, spec executor.ContainerSpec) error {
	ex := s.opts.Executor
	if found {
		if c.Labels[specLabel] == spec.Labels[specLabel] {
			if c.Running {
				s.step("The container %s is running", spec.Name)
				return nil
			}
			s.step("Starting the container %s", spec.Name)
			return ex.StartContainer(ctx, c.ID)
		}
		s.opts.Log.Info("mail server configuration changed; recreating its container")
		s.step("The configuration of %s changed; recreating its container", spec.Name)
		if err := ex.RemoveContainer(ctx, c.ID, true); err != nil {
			return err
		}
	}
	if err := ex.EnsureNetwork(ctx); err != nil {
		return err
	}
	s.step("Creating the container %s", spec.Name)
	id, err := ex.CreateContainer(ctx, spec)
	if errors.Is(err, executor.ErrNotFound) {
		s.opts.Log.Info("pulling mail server image", "image", spec.Image)
		if err := s.pull(ctx, spec.Image); err != nil {
			return err
		}
		id, err = ex.CreateContainer(ctx, spec)
	}
	if err != nil {
		return err
	}
	s.step("Starting the container %s", spec.Name)
	if err := ex.StartContainer(ctx, id); err != nil {
		_ = ex.RemoveContainer(context.WithoutCancel(ctx), id, true)
		return err
	}
	return nil
}

// pull pulls an image, logging one line per layer per status change.
func (s *Server) pull(ctx context.Context, image string) error {
	s.step("Pulling the image %s", image)
	last := map[string]string{}
	err := s.opts.Executor.PullImage(ctx, image, nil, func(p executor.PullProgress) {
		if p.Status == "" || last[p.Layer] == p.Status {
			return
		}
		last[p.Layer] = p.Status
		if p.Layer == "" {
			s.step("  %s", p.Status)
		} else {
			s.step("  %s: %s", p.Layer, p.Status)
		}
	})
	if err != nil {
		return fmt.Errorf("pulling %s: %w", image, err)
	}
	return nil
}

func (s *Server) restart(ctx context.Context) error {
	ex := s.opts.Executor
	c, err := ex.InspectContainer(ctx, s.opts.Name)
	if err != nil {
		return err
	}
	if err := ex.StopContainer(ctx, c.ID, 20*time.Second); err != nil {
		return err
	}
	return ex.StartContainer(ctx, c.ID)
}

func (s *Server) spec(cfg store.MailServerSettings) executor.ContainerSpec {
	o := s.opts
	spec := executor.ContainerSpec{
		Name:       o.Name,
		Image:      o.Image,
		Kind:       executor.KindService,
		ResourceID: resourceID,
		// Apps on the shared network reach it by its public name, so its certificate
		// matches the name they connect to.
		Aliases: []string{cfg.Hostname},
		Env:     map[string]string{},
		Mounts: []executor.Mount{
			{Volume: o.ConfigVolume, Target: "/etc/stalwart"},
			{Volume: o.DataVolume, Target: "/var/lib/stalwart"},
		},
	}
	if cfg.AdminUser == "" {
		// Bootstrap mode: only the admin API, with an admin the panel knows.
		spec.Env["STALWART_RECOVERY_ADMIN"] = "admin:" + cfg.RecoverySecret
	} else {
		for _, p := range Ports {
			host := p
			if h, ok := o.HostPorts[p]; ok {
				host = h
			}
			spec.Ports = append(spec.Ports, executor.PortBinding{HostIP: o.HostIP, HostPort: host, ContainerPort: p})
		}
	}
	if o.AdminPublishPort > 0 {
		spec.Ports = append(spec.Ports, executor.PortBinding{HostIP: "127.0.0.1", HostPort: o.AdminPublishPort, ContainerPort: AdminPort})
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%+v", spec)))
	spec.Labels = map[string]string{specLabel: hex.EncodeToString(sum[:8])}
	return spec
}

// waitReady waits for the admin API to answer, up to two minutes.
func waitReady(ctx context.Context, cl *Client) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var err error
	for {
		cl.mu.Lock()
		cl.account = "" // read again: it changes after the first setup
		cl.mu.Unlock()
		if err = cl.Ready(ctx); err == nil || errors.Is(err, ErrUnauthorized) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the mail server does not answer: %w", err)
		case <-time.After(time.Second):
		}
	}
}

func (s *Server) bootstrap(ctx context.Context, cfg *store.MailServerSettings) error {
	cl := &Client{BaseURL: s.adminURL(), User: "admin", Password: cfg.RecoverySecret, HTTP: &http.Client{Timeout: 30 * time.Second}}
	s.step("Waiting for the mail server to answer")
	if err := waitReady(ctx, cl); err != nil {
		return err
	}
	s.step("Running the first setup")
	// The server's own domain is its hostname: the admin is admin@<hostname>, and no
	// organisation's domain is taken by the setup.
	user, secret, err := cl.Bootstrap(ctx, cfg.Hostname, cfg.Hostname)
	if err != nil {
		return fmt.Errorf("first setup of the mail server: %w", err)
	}
	cfg.AdminUser, cfg.AdminSecret, cfg.RecoverySecret = user, secret, ""
	s.opts.Log.Info("mail server set up", "hostname", cfg.Hostname)
	return s.save(ctx, cfg)
}

func (s *Server) addSubmission(ctx context.Context, cl *Client) error {
	ls, err := cl.Listeners(ctx)
	if err != nil {
		return err
	}
	for _, l := range ls {
		for bind := range l.Bind {
			if l.Protocol == "smtp" && (bind == "[::]:587" || bind == "0.0.0.0:587") {
				return nil
			}
		}
	}
	_, err = cl.AddListener(ctx, Listener{Name: "submission", Bind: map[string]bool{"[::]:587": true}, Protocol: "smtp"})
	return err
}

// syncCertificate gives the server the certificate Caddy holds for its hostname, again
// whenever Caddy renews it. Until Caddy has one, the server uses its own self-signed one.
func (s *Server) syncCertificate(ctx context.Context, cl *Client, cfg *store.MailServerSettings) error {
	certPEM, keyPEM, err := CaddyCertificate(s.opts.ProxyDir, cfg.Hostname)
	if err != nil || certPEM == nil {
		return err
	}
	sum := sha256.Sum256(append(append([]byte{}, certPEM...), keyPEM...))
	hash := hex.EncodeToString(sum[:8])
	if hash == cfg.CertificateAt {
		return nil
	}
	id, err := cl.SetCertificate(ctx, cfg.CertificateID, string(certPEM), string(keyPEM))
	if err != nil {
		return fmt.Errorf("certificate: %w", err)
	}
	cfg.CertificateID, cfg.CertificateAt = id, hash
	s.opts.Log.Info("mail server certificate updated", "hostname", cfg.Hostname)
	return s.save(ctx, cfg)
}

// CaddyCertificate reads the certificate and key Caddy keeps for host under the proxy's
// folder (data/caddy/certificates/<issuer>/<host>/), the newest when several issuers
// have one. Nil, nil when there is none yet.
func CaddyCertificate(proxyDir, host string) (certPEM, keyPEM []byte, err error) {
	if proxyDir == "" {
		return nil, nil, nil
	}
	matches, err := filepath.Glob(filepath.Join(proxyDir, "data", "caddy", "certificates", "*", host, host+".crt"))
	if err != nil || len(matches) == 0 {
		return nil, nil, err
	}
	type found struct {
		path string
		mod  time.Time
	}
	var all []found
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil {
			all = append(all, found{m, fi.ModTime()})
		}
	}
	if len(all) == 0 {
		return nil, nil, nil
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.After(all[j].mod) })
	crt := all[0].path
	if certPEM, err = os.ReadFile(crt); err != nil {
		return nil, nil, err
	}
	if keyPEM, err = os.ReadFile(crt[:len(crt)-len(".crt")] + ".key"); err != nil {
		return nil, nil, err
	}
	return certPEM, keyPEM, nil
}

// State is what the container is doing: "off", "missing", or Docker's state.
func (s *Server) State(ctx context.Context) string {
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil || !cfg.Enabled {
		return "off"
	}
	c, err := s.opts.Executor.InspectContainer(ctx, s.opts.Name)
	switch {
	case errors.Is(err, executor.ErrNotFound):
		return "missing"
	case err != nil:
		return "unknown"
	}
	return c.State
}

// Supervise applies the settings now and every interval: it finishes the setup, restarts
// a stopped server and picks up a renewed certificate.
func (s *Server) Supervise(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	var lastErr string
	for {
		applyCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err := s.Apply(applyCtx)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			lastErr = ""
		case err.Error() != lastErr:
			s.opts.Log.Warn("mail server", "error", err)
			lastErr = err.Error()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SetRelay saves the relay outgoing mail goes through (an empty Host: none); Apply sets
// it on the server. An empty password keeps the one saved, for the same username.
func (s *Server) SetRelay(ctx context.Context, r store.MailRelay) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	if r.Host != "" && r.Password == "" && r.Username == cfg.Relay.Username {
		r.Password = cfg.Relay.Password
	}
	if r.Host == "" {
		r = store.MailRelay{}
	}
	cfg.Relay = r
	return s.opts.Store.SetMailServer(ctx, cfg)
}

// syncRelay sets the saved relay on the server when it changed since it was last set.
func (s *Server) syncRelay(ctx context.Context, cl *Client, cfg *store.MailServerSettings) error {
	want := ""
	var relay *Relay
	if r := cfg.Relay; r.Host != "" {
		relay = &Relay{Host: r.Host, Port: r.Port, TLS: r.TLS, Username: r.Username, Password: r.Password}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%t\x00%s\x00%s", r.Host, r.Port, r.TLS, r.Username, r.Password)))
		want = hex.EncodeToString(sum[:8])
	}
	if want == cfg.RelayAt {
		return nil
	}
	if err := cl.SetRelay(ctx, relay); err != nil {
		return fmt.Errorf("set the relay: %w", err)
	}
	cfg.RelayAt = want
	return s.save(ctx, cfg)
}

// syncForwardSieve sets the script that sends forwarded mail as the forwarding address,
// when the forwards changed since this process last set it.
func (s *Server) syncForwardSieve(ctx context.Context, cl *Client) error {
	addrs, domains, err := s.opts.Store.MailForwardSenders(ctx)
	if err != nil {
		return err
	}
	script := ForwardSieve(addrs, domains)
	if s.forwardSieve != nil && *s.forwardSieve == script {
		return nil
	}
	if err := cl.SetForwardSieve(ctx, script); err != nil {
		return fmt.Errorf("set the forwards' sender: %w", err)
	}
	s.forwardSieve = &script
	return nil
}

// syncSendLimit sets the sending limit when it changed since this process last set it.
func (s *Server) syncSendLimit(ctx context.Context, cl *Client, cfg *store.MailServerSettings) error {
	if s.sendLimit != nil && *s.sendLimit == cfg.HourlyLimit {
		return nil
	}
	if err := cl.SetSendLimit(ctx, cfg.HourlyLimit); err != nil {
		return fmt.Errorf("set the sending limit: %w", err)
	}
	n := cfg.HourlyLimit
	s.sendLimit = &n
	return nil
}

// SetSendLimit saves how many messages each domain may send an hour (0: no cap); Apply
// sets it on the server.
func (s *Server) SetSendLimit(ctx context.Context, perHour int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	cfg.HourlyLimit = perHour
	return s.opts.Store.SetMailServer(ctx, cfg)
}
