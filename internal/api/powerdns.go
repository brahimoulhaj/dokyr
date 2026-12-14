package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"panel/internal/account"
	"panel/internal/mail"
	"panel/internal/powerdns"
	"panel/internal/store"
)

func (s *Server) SetPowerDNS(d *powerdns.Server) { s.dnsServer = d }

func (s *Server) powerDNSRoutes(mux *http.ServeMux) {
	for _, path := range []string{"GET /api/platform/dns", "PUT /api/platform/dns", "GET /api/platform/dns/zones", "POST /api/platform/dns/zones", "PATCH /api/platform/dns/zones", "POST /api/platform/dns/mail"} {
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
	if r.URL.Path == "/api/platform/dns" {
		if r.Method == "GET" {
			writeJSON(w, 200, dns.Status(ctx))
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
		status, ok := dns.Start(*input.Enabled)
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
			var in struct {
				IP string `json:"ip"`
			}
			if !readJSON(w, r, &in) {
				return
			}
			err = dns.Create(ctx, name, in.IP)
			if err == nil {
				s.audit(r, "dns.create", "zone", name, name, "")
				if d, e := s.store.MailDomainByName(ctx, name); e == nil && !d.Pending {
					if e = s.publishMail(ctx, name); e != nil {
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
	cl, err := s.mail.Client(ctx)
	if err != nil {
		return err
	}
	sd, err := cl.Domain(ctx, d.StalwartID)
	if err != nil {
		return err
	}
	return s.dnsServer.SyncMail(ctx, name, mail.ParseZone(sd.ZoneFile))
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
		err = s.publishMail(ctx, d.Name)
	}
	if err != nil {
		s.log.Warn("mail DNS sync failed", "domain", d.Name, "error", err)
		s.audit(r, "dns.mail.failed", "zone", d.Name, d.Name, err.Error())
		return err.Error()
	}
	s.audit(r, "dns.mail", "zone", d.Name, d.Name, "")

	// Stalwart generates its second DKIM key asynchronously. Read it again
	// once, only if this is still the same active domain and zone.
	time.AfterFunc(15*time.Second, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		current, err := s.store.MailDomainByName(ctx, d.Name)
		if err != nil || current.ID != d.ID || !s.dnsServer.Status(ctx).Enabled {
			return
		}
		if err := s.publishMail(ctx, d.Name); err != nil {
			s.log.Warn("mail DNS follow-up", "domain", d.Name, "error", err)
		}
	})
	return ""
}
