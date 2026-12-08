package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"panel/internal/mail"
	"panel/internal/store"
)

// fakeStalwart keeps domains and accounts in memory and answers the JMAP calls the mail
// client makes.
type fakeStalwart struct {
	mu       sync.Mutex
	next     int
	domains  map[string]string         // id → name
	accounts map[string]map[string]any // id → object
}

func (f *fakeStalwart) id() string { f.next++; return fmt.Sprintf("s%d", f.next) }

func (f *fakeStalwart) handle(name string, args map[string]any) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch name {
	case "x:Domain/set", "x:Account/set":
		out := map[string]any{}
		if c, ok := args["create"].(map[string]any); ok {
			created := map[string]any{}
			for k, v := range c {
				id := f.id()
				obj := v.(map[string]any)
				if name == "x:Domain/set" {
					f.domains[id] = obj["name"].(string)
				} else {
					f.accounts[id] = obj
				}
				created[k] = map[string]any{"id": id}
			}
			out["created"] = created
		}
		if u, ok := args["update"].(map[string]any); ok {
			for id, patch := range u {
				for k, v := range patch.(map[string]any) {
					f.accounts[id][k] = v
				}
			}
		}
		if d, ok := args["destroy"].([]any); ok {
			for _, id := range d {
				delete(f.domains, id.(string))
				delete(f.accounts, id.(string))
			}
			out["destroyed"] = d
		}
		return out
	case "x:Domain/query":
		ids := []string{}
		for id, n := range f.domains {
			if n == args["filter"].(map[string]any)["name"] {
				ids = append(ids, id)
			}
		}
		return map[string]any{"ids": ids}
	case "x:Domain/get":
		list := []any{}
		for _, id := range args["ids"].([]any) {
			n := f.domains[id.(string)]
			zone := n + ". IN MX 10 mail.panel.test.\n" + n + `. IN TXT "v=spf1 mx -all"` + "\n" +
				"v1-rsa._domainkey." + n + `. IN TXT ( "v=DKIM1; k=rsa; p=AB" "CD" )` + "\n" +
				"_dmarc." + n + `. IN TXT "v=DMARC1; p=reject"` + "\n"
			list = append(list, map[string]any{"id": id, "name": n, "dnsZoneFile": zone})
		}
		return map[string]any{"list": list, "notFound": []string{}}
	case "x:Account/query":
		ids := []string{}
		for id, a := range f.accounts {
			if a["domainId"] == args["filter"].(map[string]any)["domainId"] {
				ids = append(ids, id)
			}
		}
		return map[string]any{"ids": ids}
	case "x:Account/get":
		list := []any{}
		for _, id := range args["ids"].([]any) {
			if _, ok := f.accounts[id.(string)]; ok {
				list = append(list, map[string]any{"id": id, "usedDiskQuota": 3 << 20})
			}
		}
		return map[string]any{"list": list}
	case "x:DkimSignature/query":
		return map[string]any{"ids": []string{}}
	case "x:DkimSignature/set":
		return map[string]any{"destroyed": []string{}}
	}
	return map[string]any{}
}

type fakeMail struct {
	cl    *mail.Client
	ready bool
}

func (m *fakeMail) Install(ctx context.Context, hostname string) (store.MailServerSettings, error) {
	return store.MailServerSettings{}, nil
}
func (m *fakeMail) Disable(context.Context) error { return nil }
func (m *fakeMail) Apply(context.Context) error   { return nil }
func (m *fakeMail) State(context.Context) string  { return "running" }
func (m *fakeMail) Host() string                  { return "panel-mail" }
func (m *fakeMail) Client(context.Context) (*mail.Client, error) {
	if !m.ready {
		return nil, mail.ErrNotReady
	}
	return m.cl, nil
}

func newFakeMail(t *testing.T) (*fakeMail, *fakeStalwart) {
	f := &fakeStalwart{domains: map[string]string{}, accounts: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jmap/session" {
			_, _ = io.WriteString(w, `{"primaryAccounts":{"urn:stalwart:jmap":"b"}}`)
			return
		}
		var req struct {
			MethodCalls [][]any `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out [][]any
		for _, c := range req.MethodCalls {
			out = append(out, []any{c[0], f.handle(c[0].(string), c[1].(map[string]any)), c[2]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
	}))
	t.Cleanup(srv.Close)
	return &fakeMail{cl: &mail.Client{BaseURL: srv.URL, User: "admin", Password: "x"}}, f
}

func TestMail(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, fs := newFakeMail(t)
	e.srv.SetMail(fm)
	e.srv.mailDNS = func(_ context.Context, rec mail.Record) (string, []string) {
		if rec.Purpose == "mx" {
			return "ok", nil
		}
		return "missing", nil
	}

	// Not installed yet: the mail endpoints say so.
	if code, body := e.call("POST", "/api/mail/domains", map[string]any{"name": "shop.ma"}); code != 409 || !strings.Contains(fmt.Sprint(body), "mail_off") {
		t.Fatalf("%d %v", code, body)
	}
	fm.ready = true
	if err := e.srv.store.SetMailServer(context.Background(), store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	server := e.must(200, "GET", "/api/mail/server", nil)
	if server["hostname"] != "mail.panel.test" || server["internal_host"] != "panel-mail" {
		t.Fatalf("server = %v", server)
	}
	e.must(409, "POST", "/api/mail/domains", map[string]any{"name": "mail.panel.test"})
	e.must(422, "POST", "/api/mail/domains", map[string]any{"name": "nodot"})
	d := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "Shop.MA"})
	dID := d["id"].(string)
	if d["name"] != "shop.ma" {
		t.Fatalf("domain = %v", d)
	}
	e.must(409, "POST", "/api/mail/domains", map[string]any{"name": "shop.ma"})

	got := e.must(200, "GET", "/api/mail/domains/"+dID+"?check=1", nil)
	recs := got["records"].([]any)
	if len(recs) != 4 {
		t.Fatalf("records = %v", recs)
	}
	for _, r := range recs {
		rec := r.(map[string]any)
		want := "missing"
		if rec["purpose"] == "mx" {
			want = "ok"
		}
		if rec["status"] != want {
			t.Fatalf("record %v", rec)
		}
		if rec["purpose"] == "dkim" && rec["value"] != "v=DKIM1; k=rsa; p=ABCD" {
			t.Fatalf("dkim %v", rec)
		}
	}

	// Mailboxes.
	acc := e.must(201, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "Anna", "display_name": "Anna", "quota_mb": 1024, "aliases": []string{"contact", "contact"}})
	if acc["address"] != "anna@shop.ma" || len(acc["password"].(string)) != 20 || len(acc["aliases"].([]any)) != 1 {
		t.Fatalf("account = %v", acc)
	}
	aID := acc["id"].(string)
	e.must(422, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "contact"})
	e.must(422, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "bob", "password": "short"})
	bob := e.must(201, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "bob", "password": "a-long-enough-password"})
	if bob["password"] != nil {
		t.Fatalf("a chosen password is echoed: %v", bob)
	}
	e.must(422, "PATCH", "/api/mail/accounts/"+aID, map[string]any{"aliases": []string{"bob"}})
	up := e.must(200, "PATCH", "/api/mail/accounts/"+aID, map[string]any{"display_name": "Anna B", "quota_mb": 0, "aliases": []string{"hello"}})
	if up["display_name"] != "Anna B" || up["quota_mb"].(float64) != 0 {
		t.Fatalf("update = %v", up)
	}
	var stored map[string]any
	for _, a := range fs.accounts {
		if a["name"] == "anna" {
			stored = a
		}
	}
	if fmt.Sprint(stored["aliases"]) != "map[0:map[domainId:s1 name:hello]]" || stored["description"] != "Anna B" {
		t.Fatalf("on the server: %v", stored)
	}
	if pw := e.must(200, "PUT", "/api/mail/accounts/"+aID+"/password", map[string]any{}); len(pw["password"].(string)) != 20 {
		t.Fatalf("password = %v", pw)
	}
	if list := e.list("/api/mail/domains/" + dID + "/accounts"); len(list) != 2 || list[0]["used_mb"].(float64) != 3 {
		t.Fatalf("accounts = %v", list)
	}

	// Another organisation sees none of it.
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})
	b := e.inOrg(orgB["id"].(string)).join("bob@b.co", "admin")
	b.must(404, "GET", "/api/mail/domains/"+dID, nil)
	b.must(404, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "x"})
	b.must(404, "DELETE", "/api/mail/accounts/"+aID, nil)
	if list := b.list("/api/mail/domains"); len(list) != 0 {
		t.Fatalf("B lists %v", list)
	}
	b.must(409, "POST", "/api/mail/domains", map[string]any{"name": "shop.ma"})

	// A domain with mailboxes stays; without them it goes, on the server too.
	e.must(409, "DELETE", "/api/mail/domains/"+dID, nil)
	e.must(204, "DELETE", "/api/mail/accounts/"+aID, nil)
	e.must(204, "DELETE", "/api/mail/accounts/"+bob["id"].(string), nil)
	e.must(204, "DELETE", "/api/mail/domains/"+dID, nil)
	if len(fs.domains) != 0 || len(fs.accounts) != 0 {
		t.Fatalf("left on the server: %v %v", fs.domains, fs.accounts)
	}
}
