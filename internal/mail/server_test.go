package mail

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/smtp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"app/internal/executor"
	"app/internal/executor/executortest"
	"app/internal/secret"
	"app/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "panel.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UseSecrets(context.Background(), box); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSpecBootstrapThenMailPorts(t *testing.T) {
	s, err := New(Options{Executor: executortest.New(), Store: testStore(t), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Name: "p-mail", ConfigVolume: "p-mail-etc", DataVolume: "p-mail-data", HostPorts: map[int]int{25: 2525}})
	if err != nil {
		t.Fatal(err)
	}
	boot := s.spec(store.MailServerSettings{Hostname: "mail.example.com", RecoverySecret: "r"})
	if boot.Env["STALWART_RECOVERY_ADMIN"] != "admin:r" || len(boot.Ports) != 0 {
		t.Fatalf("bootstrap spec: %+v", boot)
	}
	run := s.spec(store.MailServerSettings{Hostname: "mail.example.com", AdminUser: "admin@mail.example.com", AdminSecret: "a"})
	if _, ok := run.Env["STALWART_RECOVERY_ADMIN"]; ok {
		t.Fatal("recovery admin kept after the setup")
	}
	if len(run.Aliases) != 1 || run.Aliases[0] != "mail.example.com" {
		t.Fatalf("aliases: %v", run.Aliases)
	}
	if len(run.Ports) != len(Ports) || run.Ports[0].HostPort != 2525 || run.Ports[0].ContainerPort != 25 {
		t.Fatalf("ports: %+v", run.Ports)
	}
	for _, p := range run.Ports {
		if p.ContainerPort == AdminPort {
			t.Fatal("admin port published")
		}
	}
	if boot.Labels[specLabel] == run.Labels[specLabel] {
		t.Fatal("same spec hash: the container would not be recreated after the setup")
	}
	if s.spec(store.MailServerSettings{AdminUser: "x", CertificateAt: "1"}).Labels[specLabel] != s.spec(store.MailServerSettings{AdminUser: "x", CertificateAt: "2"}).Labels[specLabel] {
		t.Fatal("a certificate change would recreate the container")
	}
}

func TestOffRemovesContainerKeepsVolumes(t *testing.T) {
	ex, st := executortest.New(), testStore(t)
	s, _ := New(Options{Executor: ex, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Name: "p-mail", ConfigVolume: "e", DataVolume: "d"})
	ctx := context.Background()
	id, err := ex.CreateContainer(ctx, executor.ContainerSpec{Name: "p-mail", Kind: executor.KindService, ResourceID: resourceID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.InspectContainer(ctx, id); err == nil {
		t.Fatal("container kept while off")
	}
	// Someone else's container of that name is left alone.
	if _, err := ex.CreateContainer(ctx, executor.ContainerSpec{Name: "p-mail", Kind: executor.KindApp, ResourceID: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(ctx, "mail.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err == nil {
		t.Fatal("took over a container it does not manage")
	}
}

func TestWebmail(t *testing.T) {
	ex, st := executortest.New(), testStore(t)
	s, _ := New(Options{Executor: ex, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Name: "p-mail", ConfigVolume: "e", DataVolume: "d"})
	ctx := context.Background()
	if err := s.SetWebmail(ctx, true); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.GetMailServer(ctx)
	if err != nil || !cfg.Webmail || len(cfg.WebmailKey) != 24 {
		t.Fatalf("settings %+v %v", cfg, err)
	}
	cfg.Hostname = "mail.example.com"
	spec := s.webmailSpec(cfg)
	if spec.Name != "p-mail-webmail" || spec.Image != WebmailImage || spec.Env["ROUNDCUBEMAIL_DEFAULT_HOST"] != "ssl://mail.example.com" ||
		spec.Env["ROUNDCUBEMAIL_SMTP_SERVER"] != "tls://mail.example.com" || spec.Env["ROUNDCUBEMAIL_REQUEST_PATH"] != "/webmail/" ||
		spec.Env["ROUNDCUBEMAIL_DES_KEY"] != cfg.WebmailKey || len(spec.Ports) != 0 || !IsMail(spec.Kind, spec.ResourceID) {
		t.Fatalf("spec %+v", spec)
	}
	if s.WebmailUpstream() != "p-mail-webmail:80" {
		t.Fatal(s.WebmailUpstream())
	}
	// Started when on, removed when off, and with the mail server.
	if err := s.applyWebmail(ctx, &cfg); err != nil {
		t.Fatal(err)
	}
	if s.WebmailState(ctx) == "missing" {
		t.Fatal("webmail not started")
	}
	cfg.Webmail = false
	if err := s.applyWebmail(ctx, &cfg); err != nil {
		t.Fatal(err)
	}
	if s.WebmailState(ctx) != "missing" {
		t.Fatal("webmail kept while off")
	}
	cfg.Webmail = true
	_ = s.applyWebmail(ctx, &cfg)
	if err := s.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if s.WebmailState(ctx) != "missing" {
		t.Fatal("webmail kept with the mail server off")
	}
}

func selfSigned(t *testing.T, host string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalECPrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
}

func writeCaddyCert(t *testing.T, proxyDir, issuer, host string, certPEM, keyPEM []byte) {
	t.Helper()
	dir := filepath.Join(proxyDir, "data", "caddy", "certificates", issuer, host)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, host+".crt"), certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, host+".key"), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCaddyCertificate(t *testing.T) {
	dir := t.TempDir()
	if c, k, err := CaddyCertificate(dir, "mail.example.com"); c != nil || k != nil || err != nil {
		t.Fatalf("none yet: %v", err)
	}
	writeCaddyCert(t, dir, "acme.zerossl.com-v2-dv90", "mail.example.com", []byte("OLD"), []byte("OLDKEY"))
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(filepath.Join(dir, "data/caddy/certificates/acme.zerossl.com-v2-dv90/mail.example.com/mail.example.com.crt"), old, old)
	writeCaddyCert(t, dir, "acme-v02.api.letsencrypt.org-directory", "mail.example.com", []byte("NEW"), []byte("NEWKEY"))
	c, k, err := CaddyCertificate(dir, "mail.example.com")
	if err != nil || string(c) != "NEW" || string(k) != "NEWKEY" {
		t.Fatalf("%q %q %v", c, k, err)
	}
}

// TestRealMailServer installs Stalwart on a real Docker daemon, end to end: bootstrap,
// restart as itself, the 587 listener, the certificate from Caddy's folder, a domain and
// a mailbox that can log in. Run with MAIL_REAL=1 (pulls the image, publishes high ports).
func TestRealMailServer(t *testing.T) {
	if os.Getenv("MAIL_REAL") == "" {
		t.Skip("MAIL_REAL not set")
	}
	name := fmt.Sprintf("mailtest-%d", time.Now().Unix())
	ex, err := executor.NewDocker(executor.Options{Network: name, LabelPrefix: name})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		list, _ := ex.ListContainers(clean)
		for _, c := range list {
			_ = ex.RemoveContainer(clean, c.ID, true)
		}
		_ = exec.CommandContext(clean, "docker", "volume", "rm", name+"-etc", name+"-data").Run()
		_ = exec.CommandContext(clean, "docker", "network", "rm", name).Run()
		ex.Close()
	})
	proxyDir := t.TempDir()
	host := "mail.panel-test.example"
	certPEM, keyPEM := selfSigned(t, host)
	writeCaddyCert(t, proxyDir, "local", host, certPEM, keyPEM)
	st := testStore(t)
	s, err := New(Options{Executor: ex, Store: st, Log: slog.New(slog.NewTextHandler(os.Stderr, nil)), Name: name,
		ConfigVolume: name + "-etc", DataVolume: name + "-data", ProxyDir: proxyDir, AdminPublishPort: 18190,
		HostPorts: map[int]int{25: 12525, 465: 12465, 587: 12587, 993: 12993}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(ctx, host); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	cfg, _ := st.GetMailServer(ctx)
	if cfg.Status != store.MailReady || cfg.AdminUser == "" || cfg.RecoverySecret != "" || !cfg.Submission || cfg.CertificateID == "" {
		t.Fatalf("settings after install: %+v", cfg)
	}
	if err := s.Apply(ctx); err != nil { // nothing to do the second time
		t.Fatal(err)
	}
	cl, err := s.Client(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dom, err := cl.CreateDomain(ctx, "shop-test.example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.CreateAccount(ctx, NewAccount{Name: "anna", DomainID: dom, Password: "Anna-pass-12345"}); err != nil {
		t.Fatal(err)
	}
	// Submission on 587 with STARTTLS, presenting the certificate from Caddy's folder.
	c, err := smtp.Dial("127.0.0.1:12587")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.StartTLS(&tls.Config{ServerName: host, InsecureSkipVerify: true}); err != nil {
		t.Fatal(err)
	}
	state, _ := c.TLSConnectionState()
	if len(state.PeerCertificates) == 0 || state.PeerCertificates[0].Subject.CommonName != host {
		t.Fatalf("certificate: %+v", state.PeerCertificates)
	}
	if err := c.Auth(smtp.PlainAuth("", "anna@shop-test.example", "Anna-pass-12345", "127.0.0.1")); err != nil {
		t.Fatalf("login: %v", err)
	}
}

func TestRunKeepsOperationAndLog(t *testing.T) {
	ex, st := executortest.New(), testStore(t)
	s, _ := New(Options{Executor: ex, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Name: "p-mail", ConfigVolume: "e", DataVolume: "d"})
	ctx := context.Background()
	if _, ok := s.Operation(); ok {
		t.Fatal("an operation before any ran")
	}
	if _, err := ex.CreateContainer(ctx, executor.ContainerSpec{Name: "p-mail", Kind: executor.KindService, ResourceID: resourceID}); err != nil {
		t.Fatal(err)
	}
	if err := s.Run(ctx, ActionDisable); err != nil {
		t.Fatal(err)
	}
	op, ok := s.Operation()
	if !ok || op.Action != ActionDisable || op.Running || op.Error != "" || op.FinishedAt == nil {
		t.Fatalf("operation = %+v", op)
	}
	log := fmt.Sprint(s.OperationLog(op.ID))
	if !strings.Contains(log, "Removing the container p-mail") || !strings.Contains(log, "The mail server is off") {
		t.Fatalf("log = %s", log)
	}

	// A plain Apply, as the supervisor runs, leaves the finished operation's log alone.
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(s.OperationLog(op.ID)); got != 3 {
		t.Fatalf("log has %d lines after a plain Apply", got)
	}

	// A failed operation keeps its error.
	if _, err := ex.CreateContainer(ctx, executor.ContainerSpec{Name: "p-mail", Kind: executor.KindApp, ResourceID: "x"}); err != nil {
		t.Fatal(err)
	}
	on, limit := true, 200
	change := Change{Action: ActionInstall, Hostname: "mail.example.com", Webmail: &on, HourlyLimit: &limit}
	applied := false
	if err := s.RunChange(ctx, change, func(ctx context.Context) bool {
		cfg, err := st.GetMailServer(ctx)
		applied = err == nil && cfg.Enabled && cfg.Hostname == change.Hostname && cfg.HourlyLimit == limit && cfg.Webmail && len(cfg.WebmailKey) == 24
		return applied
	}); err == nil {
		t.Fatal("took over a container it does not manage")
	}
	if !applied {
		t.Fatal("proxy did not receive the combined settings")
	}
	if op, _ := s.Operation(); op.Action != ActionInstall || op.Running || !strings.Contains(op.Error, "not managed by this panel") {
		t.Fatalf("operation = %+v", op)
	}
}

func TestLocalMailPorts(t *testing.T) {
	s := &Server{opts: Options{HostIP: "127.0.0.1", AdminPublishPort: 18082, HostPorts: map[int]int{587: 10587}}}
	if s.adminURL() != "http://127.0.0.1:18082" {
		t.Fatal(s.adminURL())
	}
	boot := s.spec(store.MailServerSettings{})
	if len(boot.Ports) != 1 || boot.Ports[0].HostPort != 18082 || boot.Ports[0].HostIP != "127.0.0.1" {
		t.Fatalf("bootstrap bindings: %+v", boot.Ports)
	}
	run := s.spec(store.MailServerSettings{AdminUser: "admin@mail.localhost"})
	for _, p := range run.Ports {
		if p.HostIP != "127.0.0.1" || (p.ContainerPort == 587 && p.HostPort != 10587) {
			t.Fatalf("unexpected local binding: %+v", p)
		}
	}
}

func TestRunRetryAndSupersededAction(t *testing.T) {
	ex, st := executortest.New(), testStore(t)
	s, _ := New(Options{Executor: ex, Store: st, Log: slog.Default(), Name: "p-mail", ConfigVolume: "etc", DataVolume: "data"})
	ctx := t.Context()
	if _, err := ex.CreateContainer(ctx, executor.ContainerSpec{Name: "p-mail", Kind: executor.KindApp, ResourceID: "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(ctx, "mail.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err == nil {
		t.Fatal("expected occupied name")
	}
	first, ok := s.Operation()
	if !ok || first.Action != ActionInstall || first.Error == "" {
		t.Fatal(first)
	}
	if err := s.Apply(ctx); err == nil {
		t.Fatal("expected retry failure")
	}
	retry, _ := s.Operation()
	if retry.ID == first.ID || retry.Action != ActionInstall || retry.Error == "" || s.OperationLog(first.ID) != nil {
		t.Fatal(retry)
	}
	if err := s.Run(ctx, ActionDisable); err == nil {
		t.Fatal("disabled an enabled server")
	}
	if op, _ := s.Operation(); op.ID != retry.ID {
		t.Fatal("stale action replaced operation")
	}
}

func TestQueuedMailChangeReturnsWhileReconciliationBusy(t *testing.T) {
	st := testStore(t)
	s, err := New(Options{Executor: executortest.New(), Store: st, Log: slog.Default(), Name: "queued-mail", ConfigVolume: "etc", DataVolume: "data"})
	if err != nil {
		t.Fatal(err)
	}
	started, release, accepted, second := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	s.QueueChange(Change{Action: ActionDisable}, func(context.Context) bool { close(started); <-release; return true })
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("first operation did not start")
	}
	go func() {
		s.QueueChange(Change{Action: ActionDisable}, func(context.Context) bool { close(second); return true })
		close(accepted)
	}()
	select {
	case <-accepted:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("second change blocked")
	}
	select {
	case <-second:
		t.Error("second change ran before first finished")
	default:
	}
	close(release)
	select {
	case <-s.tail:
	case <-time.After(3 * time.Second):
		t.Fatal("queue did not drain")
	}
	select {
	case <-second:
	default:
		t.Fatal("second change did not run")
	}
}
