package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fakeJMAP answers /jmap/session and /jmap/ with handle, recording the calls.
type fakeJMAP struct {
	t      *testing.T
	calls  [][]any
	handle func(name string, args map[string]any) (string, any)
}

func (f *fakeJMAP) server() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if user != "admin" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/jmap/session":
			_, _ = io.WriteString(w, `{"primaryAccounts":{"urn:ietf:params:jmap:mail":"x","urn:stalwart:jmap":"b"}}`)
		case "/jmap/":
			var req struct {
				Using       []string `json:"using"`
				MethodCalls [][]any  `json:"methodCalls"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				f.t.Fatal(err)
			}
			if len(req.Using) != 2 || req.Using[1] != "urn:stalwart:jmap" {
				f.t.Fatalf("using = %v", req.Using)
			}
			var out [][]any
			for _, c := range req.MethodCalls {
				f.calls = append(f.calls, c)
				args := c[1].(map[string]any)
				if args["accountId"] != "b" {
					f.t.Fatalf("accountId = %v", args["accountId"])
				}
				name, res := f.handle(c[0].(string), args)
				out = append(out, []any{name, res, c[2]})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
		default:
			http.NotFound(w, r)
		}
	}))
}

func newClient(t *testing.T, handle func(string, map[string]any) (string, any)) (*Client, *fakeJMAP) {
	f := &fakeJMAP{t: t, handle: handle}
	srv := f.server()
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, User: "admin", Password: "secret"}, f
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestCreateAccountShape(t *testing.T) {
	c, f := newClient(t, func(name string, args map[string]any) (string, any) {
		return name, map[string]any{"created": map[string]any{"n": map[string]any{"id": "acc1"}}}
	})
	id, err := c.CreateAccount(context.Background(), NewAccount{
		Name: "anna", DomainID: "c", Description: "Anna", Password: "pw", QuotaBytes: 1 << 30,
		Aliases: []Alias{{Name: "contact", DomainID: "c"}},
	})
	if err != nil || id != "acc1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	got := asJSON(f.calls[0][1].(map[string]any)["create"])
	want := `{"n":{"@type":"User","aliases":{"0":{"domainId":"c","name":"contact"}},"credentials":{"0":{"@type":"Password","secret":"pw"}},"description":"Anna","domainId":"c","name":"anna","quotas":{"maxDiskQuota":1073741824}}}`
	if got != want {
		t.Fatalf("create =\n%s\nwant\n%s", got, want)
	}
	if f.calls[0][0] != "x:Account/set" {
		t.Fatalf("method = %v", f.calls[0][0])
	}
}

func TestSetErrors(t *testing.T) {
	c, _ := newClient(t, func(name string, args map[string]any) (string, any) {
		return name, map[string]any{"notCreated": map[string]any{"n": map[string]any{"type": "invalidProperties", "description": "bad name", "properties": []string{"name"}}}}
	})
	_, err := c.CreateDomain(context.Background(), "bad")
	if !IsType(err, "invalidProperties") || !strings.Contains(err.Error(), "bad name") {
		t.Fatalf("err = %v", err)
	}
}

func TestMethodError(t *testing.T) {
	c, _ := newClient(t, func(name string, args map[string]any) (string, any) {
		return "error", map[string]any{"type": "forbidden"}
	})
	if err := c.Action(context.Background(), "ReloadSettings"); !IsType(err, "forbidden") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnauthorized(t *testing.T) {
	c, _ := newClient(t, nil)
	c.Password = "wrong"
	if err := c.Ready(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteDomainRemovesDKIMFirst(t *testing.T) {
	c, f := newClient(t, func(name string, args map[string]any) (string, any) {
		switch name {
		case "x:Account/query":
			return name, map[string]any{"ids": []string{}}
		case "x:MailingList/get":
			return name, map[string]any{"list": []any{map[string]any{"id": "l", "name": "x", "domainId": "other"}}}
		case "x:DkimSignature/query":
			return name, map[string]any{"ids": []string{"k1", "k2"}}
		case "x:DkimSignature/set":
			return name, map[string]any{"destroyed": []string{"k1", "k2"}}
		default:
			return name, map[string]any{"destroyed": []string{"c"}}
		}
	})
	if err := c.DeleteDomain(context.Background(), "c"); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, call := range f.calls {
		names = append(names, call[0].(string))
	}
	if strings.Join(names, ",") != "x:Account/query,x:MailingList/get,x:DkimSignature/query,x:DkimSignature/set,x:Domain/set" {
		t.Fatalf("calls = %v", names)
	}
	if got := asJSON(f.calls[3][1].(map[string]any)["#destroy"]); got != `{"name":"x:DkimSignature/query","path":"/ids","resultOf":"0"}` {
		t.Fatalf("#destroy = %s", got)
	}
}

func TestSetCertificateCreatesThenUpdates(t *testing.T) {
	c, f := newClient(t, func(name string, args map[string]any) (string, any) {
		if _, ok := args["create"]; ok {
			return name, map[string]any{"created": map[string]any{"n": map[string]any{"id": "cert1"}}}
		}
		return name, map[string]any{"updated": map[string]any{}}
	})
	ctx := context.Background()
	id, err := c.SetCertificate(ctx, "", "CERT", "KEY")
	if err != nil || id != "cert1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	// create certificate, make it the default, reload
	if len(f.calls) != 3 || f.calls[1][0] != "x:SystemSettings/set" || f.calls[2][0] != "x:Action/set" {
		t.Fatalf("calls = %v", f.calls)
	}
	f.calls = nil
	if _, err := c.SetCertificate(ctx, "cert1", "CERT2", "KEY2"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || f.calls[0][0] != "x:Certificate/set" {
		t.Fatalf("calls = %v", f.calls)
	}
	if !strings.Contains(asJSON(f.calls[0][1]), `"privateKey":{"@type":"Text","secret":"KEY2"}`) {
		t.Fatalf("update = %s", asJSON(f.calls[0][1]))
	}
}

func TestBootstrap(t *testing.T) {
	c, f := newClient(t, func(name string, args map[string]any) (string, any) {
		return name, map[string]any{"updated": map[string]any{"singleton": map[string]any{"username": "admin@mail.example.com", "secret": "s3"}}}
	})
	user, secret, err := c.Bootstrap(context.Background(), "mail.example.com", "mail.example.com")
	if err != nil || user != "admin@mail.example.com" || secret != "s3" {
		t.Fatalf("%q %q %v", user, secret, err)
	}
	if !strings.Contains(asJSON(f.calls[0][1]), `"requestTlsCertificate":false`) {
		t.Fatalf("bootstrap = %s", asJSON(f.calls[0][1]))
	}
}

func TestParseZone(t *testing.T) {
	raw, err := os.ReadFile("testdata/zone.txt")
	if err != nil {
		t.Fatal(err)
	}
	recs := ParseZone(string(raw))
	if len(recs) != 18 {
		t.Fatalf("%d records", len(recs))
	}
	by := map[string]Record{}
	required := 0
	for _, r := range recs {
		by[r.Purpose+" "+r.Name] = r
		if r.Required {
			required++
		}
	}
	if required != 5 { // MX, SPF, two DKIM, DMARC
		t.Fatalf("%d required", required)
	}
	mx := by["mx shop.test"]
	if mx.Value != "mail.example.test" || mx.Priority != 10 {
		t.Fatalf("mx = %+v", mx)
	}
	rsa := by["dkim v1-rsa-20261208._domainkey.shop.test"]
	if !strings.HasPrefix(rsa.Value, "v=DKIM1; k=rsa; h=sha256; p=MIIB") || !strings.HasSuffix(rsa.Value, "IDAQAB") || strings.Contains(rsa.Value, `"`) {
		t.Fatalf("rsa = %q", rsa.Value)
	}
	if by["spf shop.test"].Value != "v=spf1 mx -all" {
		t.Fatalf("spf = %+v", by["spf shop.test"])
	}
	if r := by["discovery _imaps._tcp.shop.test"]; r.Value != "0 1 993 mail.example.test" || r.Required {
		t.Fatalf("srv = %+v", r)
	}
}

func TestServed(t *testing.T) {
	raw, err := os.ReadFile("testdata/zone.txt")
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, r := range ParseZone(string(raw)) {
		if Served(r) {
			kept = append(kept, r.Purpose+" "+r.Name)
		}
	}
	for _, r := range []Record{
		{Type: "TLSA", Name: "_25._tcp.mail.shop.test", Purpose: "autoconfig"},
		{Type: "SRV", Name: "_jmap._tcp.shop.test", Purpose: "discovery"},
		{Type: "CNAME", Name: "mta-sts.shop.test", Purpose: "mta-sts"},
	} {
		if Served(r) {
			t.Fatalf("%+v served", r)
		}
	}
	if !Served(Record{Type: "SRV", Name: "_imaps._tcp.shop.test", Purpose: "discovery"}) {
		t.Fatal("imaps SRV not served")
	}
	t.Log(kept)
}

func TestSPFCovers(t *testing.T) {
	for _, c := range []struct {
		found, want string
		ok          bool
	}{
		{"v=spf1 mx -all", "v=spf1 mx -all", true},
		{"v=spf1 +a +mx +ip4:84.247.160.44 -all", "v=spf1 mx -all", true},
		{"v=spf1 a mx ~all", "v=spf1 mx -all", false},
		{"v=spf1 include:_spf.google.com -all", "v=spf1 mx -all", false},
		{"google-site-verification=x mx -all", "v=spf1 mx -all", false},
	} {
		if got := SPFCovers(c.found, c.want); got != c.ok {
			t.Errorf("SPFCovers(%q) = %v", c.found, got)
		}
	}
}

func TestForwardSieve(t *testing.T) {
	if got := ForwardSieve(nil, nil); got != "" {
		t.Fatalf("no forwards: %q", got)
	}
	got := ForwardSieve([]string{"contact@brand.ma", "sales@shop.ma"}, []string{"fwd.ma"})
	for _, want := range []string{
		`require ["variables", "envelope"];`,
		`if not envelope :is "from" "" {`,
		"  if envelope :is \"to\" \"contact@brand.ma\" {\n    set \"envelope.from\" \"contact@brand.ma\";",
		"  elsif envelope :is \"to\" \"sales@shop.ma\" {",
		"  elsif envelope :domain :is \"to\" \"fwd.ma\" {\n    if envelope :matches \"to\" \"*\" { set \"envelope.from\" \"${1}\"; }",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("script lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "{") != strings.Count(got, "}") {
		t.Errorf("unbalanced braces:\n%s", got)
	}
}
