package mail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"panel/internal/executor"
	"panel/internal/store"
)

// Webmail is Roundcube, on the mail hostname at /webmail. People sign in with their
// mailbox address and password; it reads mail over IMAP (993) and sends over submission
// (587), on the mail hostname, which the mail container answers to on the shared network.

const (
	webmailResourceID = "webmail"
	// WebmailImage is the Roundcube the panel was checked against.
	WebmailImage = "roundcube/roundcubemail:1.6.12-apache"
	// WebmailPath is where the webmail is served on the mail hostname.
	WebmailPath = "/webmail"
)

func (s *Server) webmailName() string { return s.opts.Name + "-webmail" }

// WebmailUpstream is the webmail's address on the shared network, for the proxy.
func (s *Server) WebmailUpstream() string { return s.webmailName() + ":80" }

// SetWebmail turns the webmail on or off; Apply then starts or removes it.
func (s *Server) SetWebmail(ctx context.Context, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.opts.Store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	if err := configureWebmail(&cfg, on); err != nil {
		return err
	}
	return s.opts.Store.SetMailServer(ctx, cfg)
}

func configureWebmail(cfg *store.MailServerSettings, on bool) error {
	cfg.Webmail = on
	if on && cfg.WebmailKey == "" {
		// Roundcube's des_key is 24 characters.
		k, err := randomSecret()
		if err != nil {
			return err
		}
		cfg.WebmailKey = k[:24]
	}
	return nil
}

func (s *Server) webmailSpec(cfg store.MailServerSettings) executor.ContainerSpec {
	image := s.opts.WebmailImage
	if image == "" {
		image = WebmailImage
	}
	spec := executor.ContainerSpec{
		Name:       s.webmailName(),
		Image:      image,
		Kind:       executor.KindService,
		ResourceID: webmailResourceID,
		Env: map[string]string{
			"ROUNDCUBEMAIL_DEFAULT_HOST":        "ssl://" + cfg.Hostname,
			"ROUNDCUBEMAIL_DEFAULT_PORT":        "993",
			"ROUNDCUBEMAIL_SMTP_SERVER":         "tls://" + cfg.Hostname,
			"ROUNDCUBEMAIL_SMTP_PORT":           strconv.Itoa(587),
			"ROUNDCUBEMAIL_DB_TYPE":             "sqlite",
			"ROUNDCUBEMAIL_REQUEST_PATH":        WebmailPath + "/",
			"ROUNDCUBEMAIL_SKIN":                "elastic",
			"ROUNDCUBEMAIL_UPLOAD_MAX_FILESIZE": "25M",
			"ROUNDCUBEMAIL_DES_KEY":             cfg.WebmailKey,
		},
		Mounts: []executor.Mount{{Volume: s.webmailName() + "-db", Target: "/var/roundcube/db"}},
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%+v", spec)))
	spec.Labels = map[string]string{specLabel: hex.EncodeToString(sum[:8])}
	return spec
}

// applyWebmail starts, updates or removes the webmail as the settings say.
func (s *Server) applyWebmail(ctx context.Context, cfg *store.MailServerSettings) error {
	if !cfg.Webmail || cfg.WebmailKey == "" {
		return s.removeWebmail(ctx)
	}
	c, err := s.opts.Executor.InspectContainer(ctx, s.webmailName())
	found := err == nil
	if err != nil && !errors.Is(err, executor.ErrNotFound) {
		return err
	}
	if found && (c.Kind != executor.KindService || c.ResourceID != webmailResourceID) {
		return fmt.Errorf("a container named %s exists and is not managed by this panel; remove or rename it", s.webmailName())
	}
	return s.ensure(ctx, c, found, s.webmailSpec(*cfg))
}

func (s *Server) removeWebmail(ctx context.Context) error {
	c, err := s.opts.Executor.InspectContainer(ctx, s.webmailName())
	if errors.Is(err, executor.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.Kind != executor.KindService || c.ResourceID != webmailResourceID {
		return nil
	}
	s.opts.Log.Info("webmail turned off; removing its container")
	s.step("Removing the webmail container %s", s.webmailName())
	return s.opts.Executor.RemoveContainer(ctx, c.ID, true)
}

// WebmailState is the webmail container's state, or "missing".
func (s *Server) WebmailState(ctx context.Context) string {
	c, err := s.opts.Executor.InspectContainer(ctx, s.webmailName())
	switch {
	case errors.Is(err, executor.ErrNotFound):
		return "missing"
	case err != nil:
		return "unknown"
	}
	return c.State
}
