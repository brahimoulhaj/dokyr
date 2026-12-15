package powerdns

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/executor/executortest"
	"panel/internal/mail"
)

type failedRemoval struct{ *executortest.Fake }

func (failedRemoval) RemoveContainer(context.Context, string, bool) error {
	return fmt.Errorf("stop failed")
}

func TestOptInLifecycle(t *testing.T) {
	ex := executortest.New()
	s := New(ex, "test-dns", filepath.Join(t.TempDir(), "key"))
	ctx := t.Context()
	if st := s.Status(ctx); st.Enabled || st.Step != "" || len(ex.Specs) != 0 {
		t.Fatal(st)
	}
	ready := make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			t.Error("missing API key")
		}
		<-ready
		fmt.Fprint(w, "[]")
	}))
	defer api.Close()
	s.url = api.URL
	addresses := []string{"203.0.113.5", "2001:db8::5"}
	st, ok := s.Start(true, addresses...)
	if !ok || st.Step == "" || st.Operation == nil || st.Operation.FinishedAt != nil {
		t.Fatal(st)
	}
	_, duplicate := s.Start(true)
	close(ready)
	if duplicate {
		t.Fatal("duplicate enable")
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.Status(ctx).Step != "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if st = s.Status(ctx); !st.Enabled || st.Error != "" || st.Step != "" {
		t.Fatal(st)
	}
	id := st.Operation.ID
	log := fmt.Sprint(s.ProvisioningLog(id))
	if st.Operation.FinishedAt == nil || !strings.Contains(log, "Pull complete") || !strings.Contains(log, "PowerDNS is ready") {
		t.Fatal(log)
	}
	ex.AddLog(s.name, "stderr", "startup "+ex.Specs[0].Env["PDNS_AUTH_API_KEY"])
	lines, err := s.ContainerLog(ctx)
	if err != nil || len(lines) != 1 || lines[0].Text != "startup [redacted]" {
		t.Fatal("expected redacted container log", err)
	}
	s.ex = failedRemoval{ex}
	if _, ok := s.Start(false); !ok {
		t.Fatal("stop rejected")
	}
	for s.Status(ctx).Step != "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if st := s.Status(ctx); !st.Enabled || st.Error != "stop failed" || st.Operation.Error != st.Error || s.ProvisioningLog(id) != nil || !strings.Contains(fmt.Sprint(s.ProvisioningLog(st.Operation.ID)), "Failed: stop failed") {
		t.Fatal(st)
	}
	s.ex = ex
	spec := ex.Specs[0]
	if len(spec.Ports) != 4 || spec.Ports[0].HostPort != 53 || spec.Ports[1].Protocol != "udp" || spec.Mounts[0].Volume == "" {
		t.Fatal("incorrect DNS bindings")
	}
	for i, port := range spec.Ports {
		if port.HostIP != addresses[i/2] || port.Protocol != []string{"tcp", "udp"}[i%2] || port.HostPort != 53 || port.ContainerPort != 53 {
			t.Fatal(port)
		}
	}
	if err := s.apply(ctx, false); err != nil || s.Status(ctx).Enabled {
		t.Fatal("disable", err)
	}
}

func TestZoneAPI(t *testing.T) {
	s := New(nil, "test", filepath.Join(t.TempDir(), "key"))
	if err := os.WriteFile(s.keyPath, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-API-Key") != "test" {
			t.Error("unexpected request")
		}
		var body struct {
			Name        string
			Nameservers []string
			Zone
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Name != "example.org." || len(body.Nameservers) != 2 || len(body.Sets) != 1 || body.Sets[0].Type != "SOA" || strings.Join(body.Nameservers, " ") != "ns.provider.test. ns2.provider.test." || !strings.HasPrefix(body.Sets[0].Records[0].Content, "ns.provider.test. ") {
			t.Error(body)
		}
	}))
	defer api.Close()
	s.url = api.URL
	for _, hosts := range [][]string{nil, {"ns.example.org"}, {"example.org"}, {"192.0.2.1"}, {"ns.test", "ns.test"}, {"a.test", "b.test", "c.test"}} {
		if s.Create(t.Context(), "example.org", hosts) == nil {
			t.Fatal(hosts)
		}
	}
	if err := s.Create(t.Context(), "example.org", []string{"ns.provider.test", "ns2.provider.test"}); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"badexample.org.", "example.org.evil.", "../example.org."} {
		if err := s.Update(t.Context(), "example.org", Set{Name: host, Type: "A", Change: "DELETE"}); err == nil {
			t.Fatal(host)
		}
	}
}

func TestMailSync(t *testing.T) {
	data, err := os.ReadFile("../mail/testdata/zone.txt")
	if err != nil {
		t.Fatal(err)
	}
	records := mail.ParseZone(string(data))
	unrelated := Record{Content: `"verify=xyz"`}
	z := Zone{[]Set{{Name: "shop.test.", Type: "TXT", TTL: 123, Records: []Record{unrelated}}}}
	add, conflicts := mailChanges("shop.test", z, records)
	if len(conflicts) > 0 || len(add.Sets) < 7 {
		t.Fatal(add, conflicts)
	}
	var mx, spf, dkim bool
	for _, set := range add.Sets {
		switch {
		case set.Type == "MX":
			mx = set.Records[0].Content == "10 mail.example.test."
		case set.Name == "shop.test." && set.Type == "TXT":
			spf = len(set.Records) == 2 && set.Records[0] == unrelated && set.TTL == 123
		case strings.Contains(set.Name, "rsa"):
			dkim = strings.Contains(set.Records[0].Content, `" "`)
		}
	}
	if !mx || !spf || !dkim {
		t.Fatalf("mx %v spf %v dkim %v", mx, spf, dkim)
	}
	if repeat, _ := mailChanges("shop.test", add, records); len(repeat.Sets) != 0 {
		t.Fatal("not idempotent", repeat)
	}
	z.Sets[0].Records[0].Content = `"v=spf1 -all"`
	if _, conflicts = mailChanges("shop.test", z, records); len(conflicts) != 1 {
		t.Fatal(conflicts)
	}
	if other, _ := mailChanges("elsewhere.test", Zone{}, records); len(other.Sets) != 0 {
		t.Fatal("cross-zone write")
	}
}

func TestMailSPFReplacement(t *testing.T) {
	const value = `"v=spf1 mx -all"`
	want := []mail.Record{{Name: "example.org", Type: "TXT", Value: "v=spf1 mx -all", Required: true}}
	set := Set{Name: "example.org.", Type: "TXT", TTL: 600, Records: []Record{{Content: value, Disabled: true}}}
	changes, conflicts := mailChanges("example.org", Zone{[]Set{set}}, want)
	if len(conflicts) != 0 || len(changes.Sets) != 1 || len(changes.Sets[0].Records) != 1 || changes.Sets[0].Records[0] != (Record{Content: value}) {
		t.Fatal(changes, conflicts)
	}
	set.Records = []Record{{Content: value}, {Content: `"v=spf1 -all"`}}
	s := New(nil, "test", filepath.Join(t.TempDir(), "key"))
	if err := os.WriteFile(s.keyPath, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("overwrote a competing policy")
		}
		_ = json.NewEncoder(w).Encode(Zone{[]Set{set}})
	}))
	defer api.Close()
	s.url = api.URL
	batch := append(want, mail.Record{Name: "example.org", Type: "MX", Value: "mail.example.org", Required: true})
	if err := s.PublishMail(t.Context(), "example.org", batch); err == nil {
		t.Fatal("accepted a partial automatic batch")
	}
	if err := s.SyncMail(t.Context(), "example.org", want); err == nil || !strings.Contains(err.Error(), "example.org. TXT") {
		t.Fatal(err)
	}
}

func TestReadinessAfterRestart(t *testing.T) {
	ex := executortest.New()
	s := New(ex, "test", filepath.Join(t.TempDir(), "key"))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer api.Close()
	s.url = api.URL
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		err := s.apply(ctx, true)
		cancel()
		if err == nil {
			t.Fatal("unavailable API considered ready")
		}
		s = New(ex, s.name, s.keyPath)
		s.url = api.URL
		if st := s.Status(t.Context()); !st.Running || st.Enabled || st.Error == "" {
			t.Fatal(st)
		}
	}
	if len(ex.Specs) != 1 {
		t.Fatal("retry recreated the running container")
	}
}
