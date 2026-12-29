package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"panel/internal/account"
	"panel/internal/i18n"
	"panel/internal/mail"
	"panel/internal/powerdns"
	"panel/internal/store"
)

func (s *Server) SetPowerDNS(d *powerdns.Server) { s.dnsServer = d }

const dnsNSKey = "powerdns.nameservers"

func (s *Server) powerDNSRoutes(mux *http.ServeMux) {
	for _, path := range []string{"PUT /api/platform/dns/nameservers", "GET /api/platform/dns/logs", "GET /api/platform/dns", "PUT /api/platform/dns", "GET /api/platform/dns/zones", "POST /api/platform/dns/zones", "PATCH /api/platform/dns/zones", "POST /api/platform/dns/mail"} {
		mux.HandleFunc(path, s.requireAuth(sessionOnly(platformOnly(serverOwnerOnly(s.handlePowerDNS)))))
	}
}

func (s *Server) handlePowerDNS(w http.ResponseWriter, r *http.Request) {
	dns := s.dnsServer
	if dns == nil {
		writeError(w, 503, "unavailable", "PowerDNS is not configured")
		return
	}
	ctx := r.Context()
	if r.URL.Path == "/api/platform/dns/logs" {
		if id := r.URL.Query().Get("operation"); id != "" {
			lines := dns.ProvisioningLog(id)
			if lines == nil {
				writeError(w, 404, "not_found", "this provisioning log is no longer available")
				return
			}
			writeJSON(w, 200, lines)
			return
		}
		lines, err := dns.ContainerLog(ctx)
		if err != nil {
			s.internal(w, "PowerDNS logs", err)
			return
		}
		writeJSON(w, 200, lines)
		return
	}
	if r.URL.Path == "/api/platform/dns/nameservers" {
		var input struct {
			Hosts []string `json:"nameservers"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		for i, h := range input.Hosts {
			input.Hosts[i] = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
		}
		if err := powerdns.ValidateNameservers(input.Hosts); err != nil {
			invalid(w, err.Error())
			return
		}
		value := strings.Join(input.Hosts, " ")
		if err := s.store.SetSetting(ctx, dnsNSKey, value); err != nil {
			s.internal(w, "save nameservers", err)
			return
		}
		s.audit(r, "dns.nameservers", "powerdns", "", "", value)
		writeJSON(w, 200, input)
		return
	}
	if r.URL.Path == "/api/platform/dns" {
		if r.Method == "GET" {
			value, _, err := s.store.GetSetting(ctx, dnsNSKey)
			if err != nil {
				s.internal(w, "read nameservers", err)
				return
			}
			status := dns.Status(ctx)
			writeJSON(w, 200, struct {
				Hosts []string `json:"nameservers"`
				powerdns.Status
				Cause     *causeJSON `json:"cause,omitempty"`
				Addresses []string   `json:"server_addresses,omitempty"`
			}{Status: status, Cause: causeOf(i18n.FromRequest(r), status.Error), Hosts: strings.Fields(value), Addresses: s.serverAddrs()})
			return
		}
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			invalid(w, "enabled is required")
			return
		}
		status, ok := dns.Start(*input.Enabled, s.serverAddrs()...)
		if !ok {
			writeError(w, 409, "busy", "PowerDNS is busy")
			return
		}
		s.audit(r, "dns.server", "powerdns", "", "", status.Step)
		writeJSON(w, 202, status)
		return
	}
	if !dns.Status(ctx).Enabled {
		writeError(w, 409, "disabled", "PowerDNS is not running")
		return
	}
	name := r.URL.Query().Get("name")
	var result any
	var err error
	switch r.Method {
	case "GET":
		if name == "" {
			result, err = dns.Zones(ctx)
		} else {
			result, err = dns.Read(ctx, name)
		}
	case "PATCH":
		var set powerdns.Set
		if !readJSON(w, r, &set) {
			return
		}
		err = dns.Update(ctx, name, set)
		if err == nil {
			s.audit(r, "dns.records", "zone", name, set.Name, set.Change+" "+set.Type)
		}
	case "POST":
		if !powerdns.Valid(name) {
			invalid(w, "enter a valid domain")
			return
		}
		if r.URL.Path == "/api/platform/dns/mail" {
			err = s.publishMail(ctx, name)
			if err == nil {
				s.audit(r, "dns.mail", "zone", name, name, "")
			}
		} else {
			value, _, e := s.store.GetSetting(ctx, dnsNSKey)
			if e != nil {
				s.internal(w, "read nameservers", e)
				return
			}
			err = dns.Create(ctx, name, strings.Fields(value))
			if err == nil {
				s.audit(r, "dns.create", "zone", name, name, "")
				if d, e := s.store.MailDomainByName(ctx, name); e == nil && !d.Pending {
					if e = s.publishDomain(ctx, d, true); e != nil {
						result = map[string]string{"warning": e.Error()}
					}
				}
			}
		}
	}
	if err != nil {
		writeError(w, 422, "dns_error", err.Error())
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) publishMail(ctx context.Context, name string) error {
	d, err := s.store.MailDomainByName(ctx, name)
	if err != nil || d.Pending || s.mail == nil {
		return errors.New("enable mail for this domain first")
	}
	return s.publishDomain(ctx, d, false)
}

func (s *Server) publishDomain(ctx context.Context, d store.MailDomain, automatic bool) error {
	if s.mail == nil {
		return mail.ErrNotReady
	}
	cl, err := s.mail.Client(ctx)
	if err != nil {
		return err
	}
	var records []mail.Record
	for attempt := 0; ; attempt++ {
		sd, err := cl.Domain(ctx, d.StalwartID)
		if err != nil {
			return err
		}
		records = mail.ParseZone(sd.ZoneFile)
		if !automatic || hasDKIMKeys(d.Name, records) {
			break
		}
		if attempt == 4 {
			return errors.New("DKIM keys are not ready. Use Sync when both keys are available")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	s.mailDNSWrite.Lock()
	defer s.mailDNSWrite.Unlock()
	current, err := s.store.MailDomainByName(ctx, d.Name)
	if err != nil || current.ID != d.ID || current.Pending || current.StalwartID != d.StalwartID {
		return errors.New("mail domain changed during DNS sync")
	}
	if automatic {
		return s.dnsServer.PublishMail(ctx, d.Name, records)
	}
	return s.dnsServer.SyncMail(ctx, d.Name, records)
}

// Stalwart generates its RSA and Ed25519 selectors asynchronously.
func hasDKIMKeys(name string, records []mail.Record) bool {
	selectors := make(map[string]bool)
	for _, r := range records {
		if r.Purpose == "dkim" && mail.Served(r) && strings.HasSuffix(r.Name, "._domainkey."+name) {
			selectors[r.Name] = true
		}
	}
	return len(selectors) >= 2
}

// Match sessionOnly(platformOnly(serverOwnerOnly(...))) on direct DNS writes.
func canPublishMail(ctx context.Context) bool {
	u := userFrom(ctx)
	return tokenFrom(ctx) == nil && u.PlatformAdmin && u.Role == account.RoleOwner
}

// A tenant adding a domain must never be able to publish its own proof.
func (s *Server) autoPublishMail(r *http.Request, d store.MailDomain) string {
	if s.dnsServer == nil || d.Pending || !canPublishMail(r.Context()) {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if !s.dnsServer.Status(ctx).Enabled {
		return ""
	}
	zones, err := s.dnsServer.Zones(ctx)
	if err == nil {
		if !slices.Contains(zones, d.Name) {
			return ""
		}
		err = s.publishDomain(ctx, d, true)
	}
	if err != nil {
		s.log.Warn("mail DNS sync failed", "domain", d.Name, "error", err)
		s.audit(r, "dns.mail.failed", "zone", d.Name, d.Name, err.Error())
		return err.Error()
	}
	s.audit(r, "dns.mail", "zone", d.Name, d.Name, "")
	return ""
}
