package powerdns

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"app/internal/mail"
	"app/internal/proxy"
)

type Record struct {
	Content  string `json:"content"`
	Disabled bool   `json:"disabled"`
}
type Set struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	Change  string   `json:"changetype,omitempty"`
	Records []Record `json:"records"`
}
type Zone struct {
	Sets []Set `json:"rrsets"`
}

func Valid(name string) bool { return strings.Contains(name, ".") && proxy.ValidHost(name) == nil }

func (s *Server) Read(ctx context.Context, name string) (Zone, error) {
	var z Zone
	if !Valid(name) {
		return z, errors.New("invalid zone name")
	}
	err := s.request(ctx, "GET", "/"+name+".", nil, &z)
	return z, err
}

func ValidateNameservers(hosts []string) error {
	if len(hosts) < 1 || len(hosts) > 2 {
		return errors.New("configure one or two shared nameservers in Domains → PowerDNS")
	}
	for i, host := range hosts {
		if !Valid(host) || (i > 0 && host == hosts[0]) {
			return errors.New("enter distinct nameserver hostnames")
		}
	}
	return nil
}

func (s *Server) Create(ctx context.Context, name string, hosts []string, imported ...Set) error {
	if !Valid(name) || len(name) > 249 {
		return errors.New("enter a valid domain")
	}
	if err := ValidateNameservers(hosts); err != nil {
		return err
	}
	var ns []string
	for _, host := range hosts {
		if inZone(host+".", name) {
			return errors.New("keep the domain hosting your shared nameservers at its external DNS provider")
		}
		ns = append(ns, host+".")
	}
	for _, set := range imported {
		if set.Change != "" {
			return errors.New("unexpected record change")
		}
		set.Change = "REPLACE"
		if err := validateSet(name, set); err != nil {
			return err
		}
	}
	s.edits.Lock()
	defer s.edits.Unlock()
	soa := Set{Name: name + ".", Type: "SOA", TTL: 3600, Records: []Record{{Content: ns[0] + " hostmaster." + name + ". 1 10800 3600 604800 300"}}}
	return s.request(ctx, "POST", "", map[string]any{"kind": "Native", "name": name + ".", "nameservers": ns, "rrsets": append([]Set{soa}, imported...), "soa_edit_api": "INCREASE"}, nil)
}

func inZone(host, name string) bool {
	return host == name+"." || strings.HasSuffix(host, "."+name+".")
}

func validateSet(name string, set Set) error {
	if !Valid(name) || !inZone(set.Name, name) || strings.ContainsAny(set.Name, " /\\\r\n\t") || strings.Contains(set.Name, "..") {
		return errors.New("invalid record name")
	}
	switch set.Type {
	case "A", "AAAA", "TXT", "CNAME", "MX", "SRV", "CAA":
	default:
		return errors.New("unsupported record type")
	}
	if set.Change != "DELETE" && set.Change != "REPLACE" {
		return errors.New("invalid change")
	}
	if set.Change == "REPLACE" && (set.TTL < 1 || set.TTL > 2147483647 || len(set.Records) == 0) {
		return errors.New("enter a TTL and at least one value")
	}
	for _, r := range set.Records {
		if strings.TrimSpace(r.Content) == "" || strings.ContainsAny(r.Content, "\r\n") {
			return errors.New("invalid record value")
		}
	}
	return nil
}

func (s *Server) Update(ctx context.Context, name string, set Set) error {
	if err := validateSet(name, set); err != nil {
		return err
	}
	s.edits.Lock()
	defer s.edits.Unlock()
	return s.request(ctx, "PATCH", "/"+name+".", Zone{[]Set{set}}, nil)
}

// PowerDNS requires presentation format, including quoted TXT chunks of at most 255 bytes.
func mailValue(r mail.Record) string {
	switch r.Type {
	case "MX":
		return fmt.Sprintf("%d %s.", r.Priority, r.Value)
	case "TXT":
		var chunks []string
		for v := r.Value; len(v) > 0; {
			n := min(255, len(v))
			chunks = append(chunks, `"`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v[:n])+`"`)
			v = v[n:]
		}
		return strings.Join(chunks, " ")
	default:
		return r.Value + "."
	}
}

// Add missing mail sets only. Keep unrelated TXT values and never replace a
// competing mail policy or destination without the owner's review.
func mailChanges(name string, z Zone, records []mail.Record) (Zone, []string) {
	var changes Zone
	var conflicts []string
	for _, r := range records {
		host := r.Name + "."
		if !mail.Served(r) || !inZone(host, name) {
			continue
		}
		value := mailValue(r)
		set := Set{Name: host, Type: r.Type, TTL: 300, Change: "REPLACE"}
		found, conflict := false, false
		matches := 0
		for _, old := range z.Sets {
			if old.Name != host {
				continue
			}
			if old.Type == "CNAME" && r.Type != "CNAME" {
				conflict = true
			}
			if old.Type != r.Type {
				continue
			}
			set.TTL = old.TTL
			for _, rec := range old.Records {
				if rec.Content == value {
					matches++
					found = found || !rec.Disabled
					continue
				}
				set.Records = append(set.Records, rec)
				if rec.Disabled {
					continue
				}
				if r.Type != "TXT" || host != name+"." || strings.HasPrefix(strings.ToLower(rec.Content), `"v=spf1`) {
					conflict = true
				}
			}
		}
		if conflict {
			conflicts = append(conflicts, host+" "+r.Type)
			continue
		}
		if found && matches == 1 {
			continue
		}
		set.Records = append(set.Records, Record{Content: value})
		changes.Sets = append(changes.Sets, set)
	}
	return changes, conflicts
}

func (s *Server) SyncMail(ctx context.Context, name string, records []mail.Record) error {
	return s.syncMail(ctx, name, records, false)
}

// PublishMail only publishes a complete batch. Manual Sync can still add
// non-conflicting records while the owner reviews existing policy.
func (s *Server) PublishMail(ctx context.Context, name string, records []mail.Record) error {
	return s.syncMail(ctx, name, records, true)
}

func (s *Server) syncMail(ctx context.Context, name string, records []mail.Record, automatic bool) error {
	s.edits.Lock()
	defer s.edits.Unlock()
	zone, err := s.Read(ctx, name)
	if err != nil {
		return err
	}
	changes, conflicts := mailChanges(name, zone, records)
	if len(changes.Sets) > 0 && (!automatic || len(conflicts) == 0) {
		if err = s.request(ctx, "PATCH", "/"+name+".", changes, nil); err != nil {
			return err
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("review existing mail records: %s", strings.Join(conflicts, ", "))
	}
	return nil
}
