package feature_test

import (
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestMailDomainsTabPropsSelectTheDomainAndItsView(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.Context()
	st := services.Store(ctx)
	if _, err := st.CreateMailDomain(ctx, "alpha.example.com", "sid-a", false); err != nil {
		t.Fatal(err)
	}
	forwarding, err := st.CreateMailDomain(ctx, "beta.example.com", "sid-b", true)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.CreateMailDomain(ctx, "gamma.example.com", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMailServer(ctx, store.MailServerSettings{Enabled: true, Hostname: "mail.example.com", AdminUser: "admin", Status: store.MailReady}); err != nil {
		t.Fatal(err)
	}
	logIn(client, owner.Email)

	client.Get("/mail?tab=domains").AssertOK().
		AssertInertia("Mail").
		AssertProp("selected_domain", func() string { d, _ := st.MailDomainByName(ctx, "alpha.example.com"); return d.ID }()).
		AssertProp("domain_view", "mailboxes").
		AssertProp("mail_ready", true)
	client.Get("/mail?tab=domains&domain="+forwarding.ID+"&view=mailboxes").AssertOK().
		AssertProp("selected_domain", forwarding.ID).
		AssertProp("domain_view", "forwards")
	client.Get("/mail?tab=domains&domain="+forwarding.ID+"&view=settings").AssertOK().
		AssertProp("domain_view", "settings")
	client.Get("/mail?tab=domains&domain="+pending.ID+"&view=settings").AssertOK().
		AssertProp("domain_view", "dns")
}

func TestMailDomainEndpointsKeepTheAdminRulesAndOriginalMessages(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	ctx := client.Context()
	st := services.Store(ctx)
	domain, err := st.CreateMailDomain(ctx, "example.com", "sid-1", false)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.CreateMailDomain(ctx, "later.example.com", "", false)
	if err != nil {
		t.Fatal(err)
	}
	box, err := st.CreateMailAccount(ctx, domain.ID, store.MailAccountInput{LocalPart: "anna", Aliases: []string{"sales"}}, "sid-anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMailForward(ctx, domain.ID, "contact", []string{"you@gmail.com"}, "sid-fwd"); err != nil {
		t.Fatal(err)
	}
	base := "/mail/domains/" + domain.ID

	m := client.ActingAs(&maintainer)
	m.PutJSON(base, map[string]any{"catch_all": ""}).AssertForbidden()
	m.PostJSON("/mail/domains/"+domain.ID+"/verify", nil).AssertForbidden()
	m.PostJSON(base+"/forwards", map[string]any{"local_part": "x", "to": []string{"a@b.com"}}).AssertForbidden()
	m.PostJSON(base+"/accounts", map[string]any{"local_part": "x"}).AssertForbidden()
	m.PostJSON(base+"/smtp", map[string]any{"description": "Shop"}).AssertForbidden()
	m.PutJSON("/mail/accounts/"+box.ID, map[string]any{}).AssertForbidden()
	m.PutJSON("/mail/accounts/"+box.ID+"/password", map[string]any{}).AssertForbidden()
	m.Delete("/mail/accounts/" + box.ID).AssertForbidden()
	m.PostJSON("/mail/accounts/"+box.ID+"/app-passwords", map[string]any{"description": "x"}).AssertForbidden()
	m.PostJSON("/mail/accounts/"+box.ID+"/notification-channel", map[string]any{"to": "a@b.com"}).AssertForbidden()
	m.GetJSON(base + "/forwards").AssertOK()
	m.GetJSON(base + "/accounts").AssertOK()

	a := client.ActingAs(&admin)
	a.GetJSON("/mail/domains/missing/forwards").AssertNotFound()
	a.GetJSON(base).AssertStatus(503)

	a.PutJSON(base, map[string]any{"catch_all": "not an address"}).
		AssertInvalidMessage("catch_all", "catch_all must be a full address like you@gmail.com, or empty")
	a.PutJSON(base, map[string]any{"catch_all": "ghost@example.com"}).
		AssertInvalidMessage("catch_all", "catch_all on the domain itself must be one of its addresses")
	a.PutJSON(base, map[string]any{"forward_only": true}).AssertStatus(409)
	a.PutJSON(base, map[string]any{"catch_all": "sales@example.com"}).AssertStatus(503)
	a.PutJSON("/mail/domains/"+pending.ID, map[string]any{"forward_only": true}).AssertStatus(409)
	a.PostJSON("/mail/domains/"+pending.ID+"/verify", nil).AssertStatus(503)

	a.PostJSON("/mail/domains/"+pending.ID+"/forwards", map[string]any{"local_part": "x", "to": []string{"a@b.com"}}).AssertStatus(409)
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "bad name", "to": []string{"a@b.com"}}).
		AssertInvalidMessage("local_part", "local_part must be the part before the @, like contact")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "info", "to": []string{"nope"}}).
		AssertInvalidMessage("to", "each address must be a full address like you@gmail.com")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "info", "to": []string{"info@example.com"}}).
		AssertInvalidMessage("to", "a forward cannot deliver to itself")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "info", "to": []string{}}).
		AssertInvalidMessage("to", "to must hold at least one address")
	many := []string{}
	for _, c := range "abcdefghijk" {
		many = append(many, string(c)+"@gmail.com")
	}
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "info", "to": many}).
		AssertInvalidMessage("to", "a forward delivers to at most 10 addresses")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "contact", "to": []string{"a@b.com"}}).
		AssertInvalidMessage("local_part", "this address is already used on the domain")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "sales", "to": []string{"a@b.com"}}).
		AssertInvalidMessage("local_part", "this address is already used on the domain")
	a.PostJSON(base+"/forwards", map[string]any{"local_part": "info", "to": []string{"a@b.com"}}).AssertStatus(503)

	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bad name"}).
		AssertInvalidMessage("local_part", "local_part must be the part before the @, like anna")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "anna"}).
		AssertInvalidMessage("local_part", "this address is already used on the domain")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "contact"}).
		AssertInvalidMessage("local_part", "this address is already used on the domain")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bob", "aliases": []string{"sales"}}).
		AssertInvalidMessage("aliases", "alias sales is already used on the domain")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bob", "aliases": []string{"Bad Alias"}}).
		AssertInvalidMessage("aliases", "each alias must be the part before the @, like contact")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bob", "quota_mb": -1}).
		AssertInvalidMessage("quota_mb", "quota_mb must be between 0 (no limit) and 1048576")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bob", "password": "short"}).
		AssertInvalidMessage("password", "password must be at least 12 characters")
	a.PostJSON(base+"/accounts", map[string]any{"local_part": "bob"}).AssertStatus(503)
	a.PostJSON("/mail/domains/"+pending.ID+"/accounts", map[string]any{"local_part": "bob"}).AssertStatus(409)

	a.PutJSON("/mail/accounts/"+box.ID, map[string]any{"local_part": "other"}).
		AssertInvalidMessage("local_part", "the address cannot change; set the password with PUT /password")
	a.PutJSON("/mail/accounts/"+box.ID, map[string]any{"password": "x"}).
		AssertInvalidMessage("local_part", "the address cannot change; set the password with PUT /password")
	a.PutJSON("/mail/accounts/"+box.ID+"/password", map[string]any{"password": "short"}).
		AssertInvalidMessage("password", "password must be at least 12 characters")
	a.PostJSON("/mail/accounts/"+box.ID+"/app-passwords", map[string]any{"description": " "}).
		AssertInvalidMessage("description", "name the device or app, in at most 64 characters")
	a.PostJSON(base+"/smtp", map[string]any{"description": ""}).
		AssertInvalidMessage("description", "name the device or app, in at most 64 characters")
	a.PostJSON(base+"/smtp", map[string]any{"local_part": "bad name", "description": "Shop"}).
		AssertInvalidMessage("local_part", "local_part must be the part before the @, like anna")

	a.PutJSON("/mail/forwards/missing", map[string]any{"to": []string{"a@b.com"}}).AssertNotFound()
}

func TestMailForwardsAreSeparateFromTheirDomainsOrganisation(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	ctx := client.Context()
	st := services.Store(ctx)
	domain, err := st.CreateMailDomain(ctx, "example.com", "sid-1", false)
	if err != nil {
		t.Fatal(err)
	}
	fwd, err := st.CreateMailForward(ctx, domain.ID, "contact", []string{"you@gmail.com"}, "sid-fwd")
	if err != nil {
		t.Fatal(err)
	}

	a := client.ActingAs(&admin)
	a.GetJSON("/mail/domains/"+domain.ID+"/forwards").AssertOK().AssertJSONPath("0.address", "contact@example.com")
	a.PutJSON("/mail/forwards/"+fwd.ID, map[string]any{"local_part": "other", "to": []string{"a@b.com"}}).
		AssertInvalidMessage("local_part", "the address of a forward cannot change")
	a.PutJSON("/mail/forwards/"+fwd.ID, map[string]any{"to": []string{"contact@example.com"}}).
		AssertInvalidMessage("to", "a forward cannot deliver to itself")
}
