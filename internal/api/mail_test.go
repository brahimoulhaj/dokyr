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
	"time"

	"panel/internal/executor"
	"panel/internal/mail"
	"panel/internal/secret"
	"panel/internal/store"
)

// fakeStalwart keeps domains and accounts in memory and answers the JMAP calls the mail
// client makes.
type fakeStalwart struct {
	mu       sync.Mutex
	next     int
	domains  map[string]string            // id → name
	accounts map[string]map[string]any    // id → object
	appPws   map[string]map[string]string // account id → app password id → description
	catchAll map[string]any               // domain id → catch-all address
	lists    map[string]map[string]any    // forward id → object
	queue    map[string]map[string]any    // queued message id → object
	retried  []string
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
					switch {
					case name == "x:Domain/set" && k == "catchAllAddress":
						f.catchAll[id] = v
					case name == "x:Domain/set":
					default:
						f.accounts[id][k] = v
					}
				}
			}
			out["updated"] = map[string]any{}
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
	case "x:AppPassword/set":
		acc := args["accountId"].(string)
		if f.appPws[acc] == nil {
			f.appPws[acc] = map[string]string{}
		}
		out := map[string]any{}
		if c, ok := args["create"].(map[string]any); ok {
			created := map[string]any{}
			for k, v := range c {
				id := f.id()
				f.appPws[acc][id] = v.(map[string]any)["description"].(string)
				created[k] = map[string]any{"id": id, "secret": "app_" + id}
			}
			out["created"] = created
		}
		if d, ok := args["destroy"].([]any); ok {
			for _, id := range d {
				delete(f.appPws[acc], id.(string))
			}
			out["destroyed"] = d
		}
		return out
	case "x:AppPassword/get":
		list := []any{}
		for id, desc := range f.appPws[args["accountId"].(string)] {
			list = append(list, map[string]any{"id": id, "description": desc, "createdAt": "2026-12-08T13:00:00Z"})
		}
		return map[string]any{"list": list}
	case "x:MailingList/set":
		out := map[string]any{}
		if c, ok := args["create"].(map[string]any); ok {
			created := map[string]any{}
			for k, v := range c {
				id := f.id()
				f.lists[id] = v.(map[string]any)
				created[k] = map[string]any{"id": id}
			}
			out["created"] = created
		}
		if u, ok := args["update"].(map[string]any); ok {
			for id, patch := range u {
				for k, v := range patch.(map[string]any) {
					f.lists[id][k] = v
				}
			}
			out["updated"] = map[string]any{}
		}
		if d, ok := args["destroy"].([]any); ok {
			for _, id := range d {
				delete(f.lists, id.(string))
			}
			out["destroyed"] = d
		}
		return out
	case "x:MailingList/get":
		list := []any{}
		for id, l := range f.lists {
			list = append(list, map[string]any{"id": id, "name": l["name"], "domainId": l["domainId"], "recipients": l["recipients"]})
		}
		return map[string]any{"list": list}
	case "x:QueuedMessage/query":
		ids := []string{}
		for id := range f.queue {
			ids = append(ids, id)
		}
		return map[string]any{"ids": ids}
	case "x:QueuedMessage/get":
		list, notFound := []any{}, []string{}
		ids, _ := args["ids"].([]any)
		for _, v := range ids {
			if m, ok := f.queue[v.(string)]; ok {
				list = append(list, m)
			} else {
				notFound = append(notFound, v.(string))
			}
		}
		return map[string]any{"list": list, "notFound": notFound}
	case "x:QueuedMessage/set":
		if u, ok := args["update"].(map[string]any); ok {
			for id := range u {
				f.retried = append(f.retried, id)
			}
		}
		if d, ok := args["destroy"].([]any); ok {
			for _, id := range d {
				delete(f.queue, id.(string))
			}
		}
		return map[string]any{"updated": map[string]any{}, "destroyed": args["destroy"]}
	case "x:DkimSignature/query":
		return map[string]any{"ids": []string{}}
	case "x:DkimSignature/set":
		return map[string]any{"destroyed": []string{}}
	}
	return map[string]any{}
}

type fakeMail struct {
	cl      *mail.Client
	ready   bool
	store   *store.Store
	webmail []bool
	mu      sync.Mutex
	op      *mail.Operation
}

func (m *fakeMail) SetWebmail(ctx context.Context, on bool) error {
	m.webmail = append(m.webmail, on)
	if m.store == nil {
		return nil
	}
	cfg, err := m.store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	cfg.Webmail = on
	return m.store.SetMailServer(ctx, cfg)
}

func (m *fakeMail) SetRelay(ctx context.Context, r store.MailRelay) error {
	cfg, err := m.store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	if r.Password == "" && r.Username == cfg.Relay.Username {
		r.Password = cfg.Relay.Password
	}
	cfg.Relay = r
	return m.store.SetMailServer(ctx, cfg)
}

func (m *fakeMail) SetSendLimit(ctx context.Context, perHour int) error {
	cfg, err := m.store.GetMailServer(ctx)
	if err != nil {
		return err
	}
	cfg.HourlyLimit = perHour
	return m.store.SetMailServer(ctx, cfg)
}

func (m *fakeMail) RunChange(ctx context.Context, change mail.Change, proxy func(context.Context) bool) error {
	if change.Webmail != nil {
		if err := m.SetWebmail(ctx, *change.Webmail); err != nil {
			return err
		}
	}
	if change.HourlyLimit != nil {
		if err := m.SetSendLimit(ctx, *change.HourlyLimit); err != nil {
			return err
		}
	}
	action := change.Action
	m.mu.Lock()
	defer m.mu.Unlock()
	m.op = &mail.Operation{ID: action, Action: action}
	return nil
}
func (m *fakeMail) Operation() (mail.Operation, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.op == nil {
		return mail.Operation{}, false
	}
	return *m.op, true
}
func (m *fakeMail) OperationLog(id string) []mail.LogLine {
	if op, ok := m.Operation(); !ok || op.ID != id {
		return nil
	}
	return []mail.LogLine{{Text: "Turning the mail server off"}}
}
func (m *fakeMail) Apply(context.Context) error  { return nil }
func (m *fakeMail) State(context.Context) string { return "running" }
func (m *fakeMail) Host() string                 { return "panel-mail" }
func (m *fakeMail) Client(context.Context) (*mail.Client, error) {
	if !m.ready {
		return nil, mail.ErrNotReady
	}
	return m.cl, nil
}

func newFakeMail(t *testing.T) (*fakeMail, *fakeStalwart) {
	f := &fakeStalwart{domains: map[string]string{}, accounts: map[string]map[string]any{}, appPws: map[string]map[string]string{},
		catchAll: map[string]any{}, lists: map[string]map[string]any{}}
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
	if server["hostname"] != "mail.panel.test" || server["internal_host"] != "mail.panel.test" {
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
	// Only the server's owner turns the mail server off: not B's admin, nor an admin of the first team.
	b.must(403, "PUT", "/api/mail/server", map[string]any{"enabled": false})
	e.join("ada@a.co", "admin").must(403, "PUT", "/api/mail/server", map[string]any{"enabled": false})
	b.must(403, "PUT", "/api/mail/server", map[string]any{"enabled": true, "webmail": true})

	// The webmail, on the mail hostname.
	fm.store = e.srv.store
	server = e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true, "webmail": true})
	<-e.srv.mailTail
	if server["webmail"] != true || server["webmail_url"] != "https://mail.panel.test/webmail/" || fmt.Sprint(fm.webmail) != "[true]" {
		t.Fatalf("server = %v, webmail calls = %v", server, fm.webmail)
	}
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true}) // unchanged
	server = e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true, "webmail": false})
	<-e.srv.mailTail
	if server["webmail"] != false || fmt.Sprint(fm.webmail) != "[true false]" {
		t.Fatalf("server = %v, webmail calls = %v", server, fm.webmail)
	}

	// A domain with mailboxes stays; without them it goes, on the server too.
	e.must(409, "DELETE", "/api/mail/domains/"+dID, nil)
	e.must(204, "DELETE", "/api/mail/accounts/"+aID, nil)
	e.must(204, "DELETE", "/api/mail/accounts/"+bob["id"].(string), nil)
	e.must(204, "DELETE", "/api/mail/domains/"+dID, nil)
	if len(fs.domains) != 0 || len(fs.accounts) != 0 {
		t.Fatalf("left on the server: %v %v", fs.domains, fs.accounts)
	}
}

func TestMailForApps(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, fs := newFakeMail(t)
	fm.ready = true
	e.srv.SetMail(fm)
	ctx := context.Background()
	if err := e.srv.store.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	dID := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "shop.ma"})["id"].(string)
	p := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	appID := e.must(201, "POST", "/api/projects/"+p+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)

	if got := e.must(200, "GET", "/api/apps/"+appID+"/mail", nil); got["connected"] != false {
		t.Fatalf("mail = %v", got)
	}
	got := e.must(200, "PUT", "/api/apps/"+appID+"/mail", map[string]any{"domain_id": dID, "from_name": "Shop"})
	acc := got["account"].(map[string]any)
	if acc["address"] != "noreply@shop.ma" || acc["kind"] != "app" {
		t.Fatalf("account = %v", acc)
	}
	app, err := e.srv.store.GetApp(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	env := app.Environment
	if env["SMTP_HOST"] != "mail.panel.test" || env["SMTP_PORT"] != "587" || env["SMTP_USER"] != "noreply@shop.ma" ||
		env["SMTP_FROM"] != "Shop <noreply@shop.ma>" || !strings.HasPrefix(env["SMTP_PASSWORD"], "app_") || !app.EnvMeta["SMTP_PASSWORD"].Secret {
		t.Fatalf("env = %v %v", env, app.EnvMeta)
	}
	first := env["SMTP_PASSWORD"]
	// Again: a new password, the old one revoked.
	e.must(200, "PUT", "/api/apps/"+appID+"/mail", map[string]any{"domain_id": dID})
	app, _ = e.srv.store.GetApp(ctx, appID)
	if app.Environment["SMTP_PASSWORD"] == first {
		t.Fatal("same password after connecting again")
	}
	accID := acc["id"].(string)
	a, _ := e.srv.store.GetMailAccount(ctx, accID)
	if n := len(fs.appPws[a.StalwartID]); n != 1 {
		t.Fatalf("%d app passwords on the server, want 1", n)
	}

	// App passwords of a mailbox, and an alert channel sending as it.
	pw := e.must(201, "POST", "/api/mail/accounts/"+accID+"/app-passwords", map[string]any{"description": "phone"})
	if !strings.HasPrefix(pw["secret"].(string), "app_") {
		t.Fatalf("app password = %v", pw)
	}
	if list := e.list("/api/mail/accounts/" + accID + "/app-passwords"); len(list) != 2 {
		t.Fatalf("app passwords = %v", list)
	}
	e.must(204, "DELETE", "/api/mail/accounts/"+accID+"/app-passwords/"+pw["id"].(string), nil)
	ch := e.must(201, "POST", "/api/mail/accounts/"+accID+"/notification-channel", map[string]any{"to": "ops@shop.ma"})
	if ch["kind"] != "email" {
		t.Fatalf("channel = %v", ch)
	}
	e.must(422, "POST", "/api/mail/accounts/"+accID+"/notification-channel", map[string]any{"to": "not an address"})

	// Another organisation cannot send as this domain.
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})
	b := e.inOrg(orgB["id"].(string)).join("bob@b.co", "admin")
	pB := b.must(201, "POST", "/api/projects", map[string]any{"name": "B"})["id"].(string)
	appB := b.must(201, "POST", "/api/projects/"+pB+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	b.must(422, "PUT", "/api/apps/"+appB+"/mail", map[string]any{"domain_id": dID})
	b.must(404, "GET", "/api/mail/accounts/"+accID+"/app-passwords", nil)

	// Disconnecting removes the variables, the password, and the account made for it.
	e.must(204, "DELETE", "/api/apps/"+appID+"/mail", nil)
	app, _ = e.srv.store.GetApp(ctx, appID)
	for _, k := range smtpVars {
		if _, ok := app.Environment[k]; ok {
			t.Fatalf("%s left on the app", k)
		}
	}
	if _, err := e.srv.store.GetMailAccount(ctx, accID); err == nil {
		t.Fatal("the app's sending account was kept")
	}
	if len(fs.accounts) != 0 {
		t.Fatalf("left on the server: %v", fs.accounts)
	}
}

func TestMailForwards(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, fs := newFakeMail(t)
	fm.ready = true
	e.srv.SetMail(fm)
	ctx := context.Background()
	if err := e.srv.store.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	d := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "brand.ma", "forward_only": true})
	dID := d["id"].(string)
	if d["forward_only"] != true {
		t.Fatalf("domain = %v", d)
	}
	// No mailboxes on a forward-only domain, for people or apps.
	e.must(409, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "anna"})
	p := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	appID := e.must(201, "POST", "/api/projects/"+p+"/apps", map[string]any{"name": "web", "image": "nginx:1", "port": 80})["id"].(string)
	e.must(409, "PUT", "/api/apps/"+appID+"/mail", map[string]any{"domain_id": dID})

	f := e.must(201, "POST", "/api/mail/domains/"+dID+"/forwards", map[string]any{"local_part": " Contact ", "to": []string{"Me@Gmail.com", "me@gmail.com", "ops@other.ma"}})
	fID := f["id"].(string)
	if f["address"] != "contact@brand.ma" || fmt.Sprint(f["to"]) != "[me@gmail.com ops@other.ma]" {
		t.Fatalf("forward = %v", f)
	}
	if len(fs.lists) != 1 {
		t.Fatalf("lists = %v", fs.lists)
	}
	for _, bad := range []map[string]any{
		{"local_part": "contact", "to": []string{"x@y.ma"}},       // taken
		{"local_part": "sales", "to": []string{}},                 // nowhere
		{"local_part": "sales", "to": []string{"Bob <b@y.ma>"}},   // not a bare address
		{"local_part": "sales", "to": []string{"b@localhost"}},    // no domain
		{"local_part": "sales", "to": []string{"sales@brand.ma"}}, // itself
		{"local_part": "a b", "to": []string{"b@y.ma"}},
	} {
		e.must(422, "POST", "/api/mail/domains/"+dID+"/forwards", bad)
	}
	f = e.must(200, "PUT", "/api/mail/forwards/"+fID, map[string]any{"to": []string{"new@gmail.com"}})
	if fmt.Sprint(f["to"]) != "[new@gmail.com]" {
		t.Fatalf("forward = %v", f)
	}
	if list := e.list("/api/mail/domains/" + dID + "/forwards"); len(list) != 1 {
		t.Fatalf("forwards = %v", list)
	}

	// The catch-all: elsewhere, or one of the domain's own addresses.
	e.must(422, "PATCH", "/api/mail/domains/"+dID, map[string]any{"catch_all": "nobody@brand.ma"})
	d = e.must(200, "PATCH", "/api/mail/domains/"+dID, map[string]any{"catch_all": "all@gmail.com"})
	if d["catch_all"] != "all@gmail.com" || fmt.Sprint(fs.catchAll) == "map[]" {
		t.Fatalf("domain = %v, server = %v", d, fs.catchAll)
	}
	for _, v := range fs.catchAll {
		if v != "all@gmail.com" {
			t.Fatalf("server catch-all = %v", v)
		}
	}
	e.must(200, "PATCH", "/api/mail/domains/"+dID, map[string]any{"catch_all": "contact@brand.ma"})

	// Mailboxes again: none may take the forward's address.
	e.must(200, "PATCH", "/api/mail/domains/"+dID, map[string]any{"forward_only": false})
	e.must(422, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "contact"})
	e.must(422, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "anna", "aliases": []string{"contact"}})
	aID := e.must(201, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "anna"})["id"].(string)
	e.must(409, "PATCH", "/api/mail/domains/"+dID, map[string]any{"forward_only": true})

	// Another team cannot see or change them.
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})
	b := e.inOrg(orgB["id"].(string)).join("bob@b.co", "admin")
	b.must(404, "GET", "/api/mail/domains/"+dID+"/forwards", nil)
	b.must(404, "PUT", "/api/mail/forwards/"+fID, map[string]any{"to": []string{"x@y.ma"}})
	b.must(404, "DELETE", "/api/mail/forwards/"+fID, nil)
	b.must(404, "PATCH", "/api/mail/domains/"+dID, map[string]any{"catch_all": ""})

	// The domain goes with its forwards, once its mailboxes are gone.
	e.must(204, "DELETE", "/api/mail/accounts/"+aID, nil)
	e.must(204, "DELETE", "/api/mail/domains/"+dID, nil)
	if len(fs.lists) != 0 {
		t.Fatalf("lists left = %v", fs.lists)
	}
}

func TestMailSMTPForApps(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, _ := newFakeMail(t)
	fm.ready = true
	e.srv.SetMail(fm)
	ctx := context.Background()
	if err := e.srv.store.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	dID := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "shop.ma"})["id"].(string)

	c := e.must(201, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"description": "Shop on Vercel"})
	if c["host"] != "mail.panel.test" || c["port"] != float64(587) || c["port_tls"] != float64(465) ||
		c["username"] != "noreply@shop.ma" || c["from"] != "noreply@shop.ma" || c["password"] == "" {
		t.Fatalf("credentials = %v", c)
	}
	accID := c["account"].(map[string]any)["id"].(string)
	// Again: the same mailbox, another app password.
	c2 := e.must(201, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"local_part": "NoReply", "description": "CRM"})
	if c2["account"].(map[string]any)["id"] != accID || c2["password"] == c["password"] {
		t.Fatalf("second = %v", c2)
	}
	if list := e.list("/api/mail/accounts/" + accID + "/app-passwords"); len(list) != 2 {
		t.Fatalf("app passwords = %v", list)
	}
	if list := e.list("/api/mail/domains/" + dID + "/accounts"); len(list) != 1 {
		t.Fatalf("mailboxes = %v", list)
	}
	e.must(422, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"description": ""})
	e.must(422, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"local_part": "a b", "description": "x"})
	e.must(201, "POST", "/api/mail/domains/"+dID+"/forwards", map[string]any{"local_part": "contact", "to": []string{"me@gmail.com"}})
	e.must(422, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"local_part": "contact", "description": "x"})

	fwd := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "brand.ma", "forward_only": true})["id"].(string)
	e.must(409, "POST", "/api/mail/domains/"+fwd+"/smtp", map[string]any{"description": "x"})
}

func TestMailDomainProof(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, fs := newFakeMail(t)
	fm.ready = true
	e.srv.SetMail(fm)
	mxHere := false
	txtHere := ""
	e.srv.mailDNS = func(_ context.Context, rec mail.Record) (string, []string) {
		if rec.Purpose == "verification" && rec.Value == txtHere {
			return "ok", nil
		}
		if rec.Purpose == "mx" && rec.Value == "mail.panel.test" && mxHere {
			return "ok", nil
		}
		return "missing", nil
	}
	if err := e.srv.store.SetMailServer(context.Background(), store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})["id"].(string)
	b := e.inOrg(orgB).join("bob@b.co", "admin")
	e.srv.SetMultiTenant(true)
	b.must(403, "GET", "/api/mail/server/operation", nil)
	b.must(403, "GET", "/api/mail/server/operation/log?id=disable", nil)

	// A team's domain waits for its MX and claim-specific TXT records; the mail server does not know it yet.
	d := b.must(201, "POST", "/api/mail/domains", map[string]any{"name": "brand.ma"})
	dID := d["id"].(string)
	if d["pending"] != true || len(fs.domains) != 0 {
		t.Fatalf("domain = %v, server = %v", d, fs.domains)
	}
	got := b.must(200, "GET", "/api/mail/domains/"+dID+"?check=1", nil)
	recs := got["records"].([]any)
	if len(recs) != 2 || recs[1].(map[string]any)["type"] != "TXT" || recs[0].(map[string]any)["type"] != "MX" || recs[0].(map[string]any)["value"] != "mail.panel.test" ||
		recs[0].(map[string]any)["status"] != "missing" {
		t.Fatalf("records = %v", recs)
	}
	b.must(409, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "anna"})
	b.must(409, "POST", "/api/mail/domains/"+dID+"/forwards", map[string]any{"local_part": "hi", "to": []string{"me@gmail.com"}})
	b.must(409, "POST", "/api/mail/domains/"+dID+"/smtp", map[string]any{"description": "x"})
	b.must(409, "PATCH", "/api/mail/domains/"+dID, map[string]any{"catch_all": "me@gmail.com"})
	// Another team cannot take the name meanwhile.
	e.must(409, "POST", "/api/mail/domains", map[string]any{"name": "brand.ma"})

	b.must(422, "POST", "/api/mail/domains/"+dID+"/verify", nil)
	mxHere = true
	txtHere = "dokyr-mail-verification=previous"
	b.must(422, "POST", "/api/mail/domains/"+dID+"/verify", nil)
	txtHere = recs[1].(map[string]any)["value"].(string)
	if txtHere != "dokyr-mail-verification="+dID {
		t.Fatal(txtHere)
	}
	d = b.must(200, "POST", "/api/mail/domains/"+dID+"/verify", nil)
	if d["pending"] != false || d["verified_at"] == "" || len(fs.domains) != 1 {
		t.Fatalf("verified = %v, server = %v", d, fs.domains)
	}
	b.must(201, "POST", "/api/mail/domains/"+dID+"/accounts", map[string]any{"local_part": "anna"})
	b.must(200, "POST", "/api/mail/domains/"+dID+"/verify", nil) // already proven: no change

	// A pending domain is deleted without the mail server.
	p := b.must(201, "POST", "/api/mail/domains", map[string]any{"name": "other.ma"})["id"].(string)
	b.must(204, "DELETE", "/api/mail/domains/"+p, nil)

	// The server's own people are trusted.
	if own := e.must(201, "POST", "/api/mail/domains", map[string]any{"name": "own.ma"}); own["pending"] != false {
		t.Fatalf("platform admin's domain = %v", own)
	}
}

func TestMailRelay(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, _ := newFakeMail(t)
	fm.ready = true
	fm.store = e.srv.store
	e.srv.SetMail(fm)
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.store.UseSecrets(context.Background(), box); err != nil {
		t.Fatal(err)
	}
	e.must(409, "PUT", "/api/mail/relay", map[string]any{"host": "smtp-relay.brevo.com"})
	if err := e.srv.store.SetMailServer(context.Background(), store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]any{
		{"host": "https://smtp.x.com"},
		{"host": "nodot"},
		{"host": "smtp.x.com", "port": 70000},
		{"host": "smtp.x.com", "username": "me"}, // no password
	} {
		e.must(422, "PUT", "/api/mail/relay", bad)
	}
	got := e.must(200, "PUT", "/api/mail/relay", map[string]any{"host": "SMTP-Relay.Brevo.com", "username": "me@x.com", "password": "s3cret"})
	relay := got["relay"].(map[string]any)
	if relay["host"] != "smtp-relay.brevo.com" || relay["port"] != float64(587) || relay["has_password"] != true || strings.Contains(mustJSON(got), "s3cret") {
		t.Fatalf("relay = %v", got)
	}
	// The password is kept when left out.
	e.must(200, "PUT", "/api/mail/relay", map[string]any{"host": "smtp-relay.brevo.com", "port": 465, "tls": true, "username": "me@x.com"})
	if cfg, _ := e.srv.store.GetMailServer(context.Background()); cfg.Relay.Password != "s3cret" || !cfg.Relay.TLS || cfg.Relay.Port != 465 {
		t.Fatalf("relay = %+v", cfg.Relay)
	}
	// A sending limit per domain.
	e.must(422, "PUT", "/api/mail/server", map[string]any{"enabled": true, "hourly_limit": -1})
	if got := e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true, "hourly_limit": 200}); got["hourly_limit"] != float64(200) {
		t.Fatalf("limit = %v", got)
	}
	<-e.srv.mailTail
	if got := e.must(200, "DELETE", "/api/mail/relay", nil); got["relay"] != nil {
		t.Fatalf("relay = %v", got)
	}
	// An admin who is not the owner cannot.
	admin := e.join("ann@b.co", "admin")
	admin.must(403, "PUT", "/api/mail/relay", map[string]any{"host": "smtp-relay.brevo.com"})
}

func TestMailQueue(t *testing.T) {
	e := newEnv(t)
	e.srv.authRate.max = 1000
	e.signIn()
	fm, fs := newFakeMail(t)
	fm.ready = true
	e.srv.SetMail(fm)
	e.srv.mailDNS = func(context.Context, mail.Record) (string, []string) { return "ok", nil }
	if err := e.srv.store.SetMailServer(context.Background(), store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test"}); err != nil {
		t.Fatal(err)
	}
	orgB := e.must(201, "POST", "/api/orgs", map[string]any{"name": "Beta Corp"})["id"].(string)
	b := e.inOrg(orgB).join("bob@b.co", "admin")
	e.srv.SetMultiTenant(true)
	dB := b.must(201, "POST", "/api/mail/domains", map[string]any{"name": "beta.ma"})["id"].(string)
	b.must(200, "POST", "/api/mail/domains/"+dB+"/verify", nil)

	code := 421
	fs.queue = map[string]map[string]any{
		"q1": {"id": "q1", "returnPath": "app@beta.ma", "createdAt": "2026-12-08T10:00:00Z", "nextRetry": "2026-12-08T10:05:00Z", "size": 120,
			"recipients": map[string]any{"x@gmail.com": map[string]any{"retryCount": 2, "status": map[string]any{
				"@type": "TemporaryFailure", "responseHostname": "mx.gmail.com", "responseCode": code, "responseMessage": "try again later"}}}},
		"q2": {"id": "q2", "returnPath": "noreply@alpha.ma", "createdAt": "2026-12-08T11:00:00Z", "size": 50,
			"recipients": map[string]any{"y@yahoo.com": map[string]any{"status": map[string]any{"@type": "Scheduled"}}}},
	}
	// The platform admin sees all; a team, what its own domains send.
	if list := e.list("/api/mail/queue"); len(list) != 2 || list[0]["id"] != "q2" {
		t.Fatalf("admin queue = %v", list)
	}
	list := b.list("/api/mail/queue")
	if len(list) != 1 || list[0]["from"] != "app@beta.ma" {
		t.Fatalf("team queue = %v", list)
	}
	r := list[0]["recipients"].([]any)[0].(map[string]any)
	if r["state"] != "retrying" || r["error"] != "421 try again later" || r["host"] != "mx.gmail.com" || r["retries"] != float64(2) {
		t.Fatalf("recipient = %v", r)
	}
	b.must(404, "POST", "/api/mail/queue/q2/retry", nil)
	b.must(404, "DELETE", "/api/mail/queue/q2", nil)
	b.must(204, "POST", "/api/mail/queue/q1/retry", nil)
	if len(fs.retried) != 1 || fs.retried[0] != "q1" {
		t.Fatalf("retried = %v", fs.retried)
	}
	b.must(204, "DELETE", "/api/mail/queue/q1", nil)
	if _, ok := fs.queue["q1"]; ok {
		t.Fatal("q1 still queued")
	}
	b.must(404, "DELETE", "/api/mail/queue/q1", nil)
}

func TestMailServerOperation(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	fm, _ := newFakeMail(t)
	fm.store = e.srv.store
	e.srv.SetMail(fm)
	if code, body := e.raw("GET", "/api/mail/server/operation", nil); code != 200 || strings.TrimSpace(string(body)) != "null" {
		t.Fatalf("no operation yet = %d %s", code, body)
	}
	if err := e.srv.store.SetMailServer(context.Background(), store.MailServerSettings{Enabled: true, Status: store.MailReady, Hostname: "mail.panel.test", AdminUser: "admin"}); err != nil {
		t.Fatal(err)
	}

	// Turning off answers at once; the work goes on in the background as an operation.
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": false})
	deadline := time.Now().Add(2 * time.Second)
	for {
		if op, ok := fm.Operation(); ok {
			if op.Action != mail.ActionDisable {
				t.Fatalf("operation = %+v", op)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turning off ran no operation")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if op := e.must(200, "GET", "/api/mail/server/operation", nil); op["action"] != "disable" {
		t.Fatalf("operation = %v", op)
	}
	e.must(404, "GET", "/api/mail/server/operation/log?id=old", nil)
	if lines := e.list("/api/mail/server/operation/log?id=disable"); len(lines) != 1 || lines[0]["text"] != "Turning the mail server off" {
		t.Fatalf("log = %v", lines)
	}
	// Maintainers do not see it.
	e.join("max@a.co", "maintainer").must(403, "GET", "/api/mail/server/operation", nil)
}

func TestRetryMailInstall(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	fm, _ := newFakeMail(t)
	e.srv.SetMail(fm)
	if err := e.srv.store.SetMailServer(t.Context(), store.MailServerSettings{Enabled: true, Hostname: "mail.example.org", Status: store.MailInstalling}); err != nil {
		t.Fatal(err)
	}
	e.srv.mailChange.Lock()
	e.must(409, "PUT", "/api/mail/server", map[string]any{"enabled": false})
	e.srv.mailChange.Unlock()
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true})
	<-e.srv.mailTail
	if op, ok := fm.Operation(); !ok || op.Action != mail.ActionInstall {
		t.Fatal(op)
	}
}

func TestMailChangeQueuesDuringReconciliation(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	fm, _ := newFakeMail(t)
	e.srv.SetMail(fm)
	// Hold the first worker at the service lock.
	fm.mu.Lock()
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": false})
	first := e.srv.mailTail
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true, "hostname": "mail.example.org"})
	fm.mu.Unlock()
	select {
	case <-e.srv.mailTail:
	case <-time.After(2 * time.Second):
		t.Fatal("mail queue stalled")
	}
	select {
	case <-first:
	default:
		t.Fatal("second change finished before first")
	}
	if op, ok := fm.Operation(); !ok || op.Action != mail.ActionInstall {
		t.Fatal(op)
	}
}

func TestQueuedMailLimitUsesInstalledHostname(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	ctx := t.Context()
	m, err := mail.New(mail.Options{Executor: e.ex, Store: e.srv.store, Log: e.srv.log, Name: "test-mail", ConfigVolume: "etc", DataVolume: "data"})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetMail(m)
	// Stop reconciliation at inspection, after the worker saves the settings.
	if _, err := e.ex.CreateContainer(ctx, executor.ContainerSpec{Name: m.Host(), Kind: executor.KindApp, ResourceID: "other"}); err != nil {
		t.Fatal(err)
	}
	cfg := store.MailServerSettings{Hostname: "old.example.org"}
	if err := e.srv.store.SetMailServer(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	install := make(chan struct{})
	e.srv.mailTail = install
	e.must(200, "PUT", "/api/mail/server", map[string]any{"enabled": true, "hourly_limit": 200})
	cfg.Hostname, cfg.AdminUser, cfg.Enabled, cfg.Status = "new.example.org", "admin", true, store.MailReady
	if err := e.srv.store.SetMailServer(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	close(install)
	<-e.srv.mailTail
	got, err := e.srv.store.GetMailServer(ctx)
	if err != nil || got.Hostname != cfg.Hostname || got.HourlyLimit != 200 {
		t.Fatalf("hostname %q, limit %d, error %v", got.Hostname, got.HourlyLimit, err)
	}
	e.must(409, "PUT", "/api/mail/server", map[string]any{"enabled": true, "hostname": "old.example.org"})
}
