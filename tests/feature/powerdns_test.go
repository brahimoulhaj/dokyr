package feature_test

import (
	"path/filepath"
	"testing"

	"app/database/factories"
	"app/internal/executor/executortest"
	"app/internal/powerdns"
	"app/services"
	"app/tests"
)

func TestPowerDNSPlatformSession(t *testing.T) {
	c := tests.New(t)
	svc := services.From(c.Context())
	svc.MultiTenant = true
	svc.PowerDNS = powerdns.New(executortest.New(), "test-dns", filepath.Join(t.TempDir(), "key"))
	owner := c.Create(factories.User.State(factories.PlatformAdmin))
	admin := c.Create(factories.User.State(factories.Admin))
	tenant := c.Create(factories.User)
	const path = "/settings/data/platform/dns"
	ns := map[string]any{"nameservers": []string{"NS.Provider.test."}}
	c.Get(path).AssertRedirect("/login")
	c.ActingAs(&admin).GetJSON("/mail/server/operation").AssertForbidden()
	c.ActingAs(&admin).GetJSON("/mail/server/operation/log?id=test").AssertForbidden()
	c.ActingAs(&tenant).PutJSON(path+"/nameservers", ns).AssertForbidden()
	for _, suffix := range []string{"", "/logs", "/zones", "/discover?name=example.org"} {
		c.ActingAs(&tenant).GetJSON(path + suffix).AssertForbidden()
	}
	c.ActingAs(&owner).PutJSON(path+"/nameservers", ns).AssertOK()
	c.ActingAs(&owner).PutJSON(path+"/nameservers", map[string]any{"nameservers": []string{"ns.test", "NS.test."}}).AssertStatus(422)
	c.ActingAs(&owner).GetJSON(path).AssertOK().AssertJSONPath("nameservers.0", "ns.provider.test")
	c.ActingAs(&owner).GetJSON(path + "/zones").AssertStatus(409)
	c.ActingAs(&owner).GetJSON(path + "/logs?operation=old").AssertStatus(404)
}

func TestSingleTenantDNSOwner(t *testing.T) {
	c := tests.New(t)
	svc := services.From(c.Context())
	svc.PowerDNS = powerdns.New(executortest.New(), "test-dns", filepath.Join(t.TempDir(), "key"))
	owner := c.Create(factories.User)
	admin := c.Create(factories.User.State(factories.Admin))
	const path = "/settings/data/platform/dns"
	c.ActingAs(&owner).GetJSON(path).AssertOK()
	c.ActingAs(&owner).PutJSON(path+"/nameservers", map[string]any{"nameservers": []string{"ns.example.test"}}).AssertOK()
	c.ActingAs(&admin).GetJSON(path).AssertForbidden()
	c.ActingAs(&admin).Get("/domains").AssertInertia("Routing").AssertProp("auth.server_owner", false)
}
