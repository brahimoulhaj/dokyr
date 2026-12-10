package mail

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRealStalwart runs the client against a Stalwart that has left bootstrap mode:
//
//	MAIL_TEST_URL=http://127.0.0.1:18080 MAIL_TEST_USER=admin@… MAIL_TEST_PASSWORD=… go test ./internal/mail -run Real
func TestRealStalwart(t *testing.T) {
	url := os.Getenv("MAIL_TEST_URL")
	if url == "" {
		t.Skip("MAIL_TEST_URL not set")
	}
	c := &Client{BaseURL: url, User: os.Getenv("MAIL_TEST_USER"), Password: os.Getenv("MAIL_TEST_PASSWORD")}
	ctx := context.Background()
	if err := c.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	const name = "real-test.example"
	if id, err := c.FindDomain(ctx, name); err != nil {
		t.Fatal(err)
	} else if id != "" {
		ids, _ := c.DomainAccounts(ctx, id)
		for _, a := range ids {
			_ = c.DeleteAccount(ctx, a)
		}
		if err := c.DeleteDomain(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	dom, err := c.CreateDomain(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	// The DKIM keys are made just after the domain: the zone lists them a moment later.
	var d Domain
	purposes := map[string]bool{}
	for range 20 {
		if d, err = c.Domain(ctx, dom); err != nil {
			t.Fatal(err)
		}
		purposes = map[string]bool{}
		for _, r := range ParseZone(d.ZoneFile) {
			purposes[r.Purpose] = true
		}
		if purposes["dkim"] {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	for _, p := range []string{"mx", "spf", "dkim", "dmarc"} {
		if !purposes[p] {
			t.Fatalf("no %s record in %q", p, d.ZoneFile)
		}
	}
	acc, err := c.CreateAccount(ctx, NewAccount{Name: "anna", DomainID: dom, Description: "Anna", Password: "first-Pass-123", QuotaBytes: 50 << 20,
		Aliases: []Alias{{Name: "contact", DomainID: dom}}})
	if err != nil {
		t.Fatal(err)
	}
	appID, appSecret, err := c.CreateAppPassword(ctx, acc, "phone")
	if err != nil || appSecret == "" {
		t.Fatalf("app password %q %v", appSecret, err)
	}
	if err := c.SetPassword(ctx, acc, "second-Pass-456"); err != nil {
		t.Fatal(err)
	}
	// Changing the password keeps the app passwords.
	if aps, err := c.AppPasswords(ctx, acc); err != nil || len(aps) != 1 || aps[0].ID != appID || aps[0].Description != "phone" {
		t.Fatalf("app passwords after a password change: %+v %v", aps, err)
	}
	if err := c.DeleteAppPassword(ctx, acc, appID); err != nil {
		t.Fatal(err)
	}
	if aps, _ := c.AppPasswords(ctx, acc); len(aps) != 0 {
		t.Fatalf("app password kept: %+v", aps)
	}
	if err := c.SetAliases(ctx, acc, []Alias{{Name: "hello", DomainID: dom}}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetQuota(ctx, acc, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.SetDescription(ctx, acc, ""); err != nil {
		t.Fatal(err)
	}
	ids, err := c.DomainAccounts(ctx, dom)
	if err != nil || len(ids) != 1 || ids[0] != acc {
		t.Fatalf("accounts %v %v", ids, err)
	}
	if use, err := c.Usage(ctx, ids); err != nil || len(use) != 1 {
		t.Fatalf("usage %v %v", use, err)
	}
	if err := c.DeleteDomain(ctx, dom); err == nil {
		t.Fatal("a domain with an account was deleted")
	} else {
		t.Log("domain with an account:", err)
	}
	if err := c.DeleteAccount(ctx, acc); err != nil {
		t.Fatal(err)
	}
	// Forwards and the catch-all, to an address elsewhere.
	fw, err := c.CreateForward(ctx, "hello", dom, []string{"someone@example.net"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetForward(ctx, fw, []string{"a@example.net", "b@example.net"}); err != nil {
		t.Fatal(err)
	}
	fws, err := c.Forwards(ctx, dom)
	if err != nil || len(fws) != 1 || fws[0].Name != "hello" || len(fws[0].Recipients) != 2 || !fws[0].Recipients["b@example.net"] {
		t.Fatalf("forwards %+v %v", fws, err)
	}
	if err := c.SetCatchAll(ctx, dom, "all@example.net"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetCatchAll(ctx, dom, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDomain(ctx, dom); err == nil {
		t.Fatal("a domain with a forward was deleted")
	}
	if err := c.DeleteForward(ctx, fw); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDomain(ctx, dom); err != nil {
		t.Fatal(err)
	}
	if id, _ := c.FindDomain(ctx, name); id != "" {
		t.Fatalf("domain still there: %s", id)
	}
	ls, err := c.Listeners(ctx)
	if err != nil || len(ls) == 0 {
		t.Fatalf("listeners %v %v", ls, err)
	}
}

// TestRealRelay sets a relay on a real Stalwart, changes it and removes it.
func TestRealRelay(t *testing.T) {
	url := os.Getenv("MAIL_TEST_URL")
	if url == "" {
		t.Skip("MAIL_TEST_URL not set")
	}
	c := &Client{BaseURL: url, User: os.Getenv("MAIL_TEST_USER"), Password: os.Getenv("MAIL_TEST_PASSWORD")}
	ctx := context.Background()
	routeNamed := func() (n int) {
		var routes []struct {
			Name string `json:"name"`
		}
		if err := c.get(ctx, "x:MtaRoute", nil, []string{"name"}, &routes); err != nil {
			t.Fatal(err)
		}
		for _, r := range routes {
			if r.Name == RelayRoute {
				n++
			}
		}
		return n
	}
	strategy := func() string {
		var s []struct {
			Route struct {
				Else string `json:"else"`
			} `json:"route"`
		}
		if err := c.get(ctx, "x:MtaOutboundStrategy", []string{"singleton"}, []string{"route"}, &s); err != nil {
			t.Fatal(err)
		}
		return s[0].Route.Else
	}
	if err := c.SetRelay(ctx, &Relay{Host: "smtp.relay-test.example", Port: 587, Username: "u", Password: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRelay(ctx, &Relay{Host: "smtp.relay-test.example", Port: 465, TLS: true}); err != nil {
		t.Fatal(err)
	}
	if routeNamed() != 1 || strategy() != "'"+RelayRoute+"'" {
		t.Fatalf("routes %d, strategy %s", routeNamed(), strategy())
	}
	if err := c.SetRelay(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if routeNamed() != 0 || strategy() != "'mx'" {
		t.Fatalf("after removal: routes %d, strategy %s", routeNamed(), strategy())
	}
}
