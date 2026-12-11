package feature_test

import (
	"context"
	"net/http"
	"testing"

	"app/database/factories"
	"app/internal/update"
	"app/services"
	"app/tests"
)

type stubUpdater struct {
	info    update.Info
	applied bool
}

func (u *stubUpdater) Info() update.Info                 { return u.info }
func (u *stubUpdater) Check(context.Context) update.Info { return u.info }
func (u *stubUpdater) Apply(context.Context) error       { u.applied = true; return nil }

func TestUpdatesCheckAndApplyEnforceAdminRole(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	stub := &stubUpdater{
		info: update.Info{
			Version:     "0.9.0",
			Supported:   true,
			Available:   true,
			Latest:      "1.0.0",
			LatestImage: "ghcr.io/dokyr/dokyr:1.0.0",
			Status:      update.StatusIdle,
		},
	}
	services.From(client.Context()).Updater = stub

	// Guests are redirected to /login.
	client.Get("/updates").AssertRedirect("/login")

	// Maintainers can check updates, but cannot apply them.
	client.ActingAs(&maintainer).Get("/").
		AssertOK().
		AssertProp("updates.available", true).
		AssertProp("updates.latest", "1.0.0")

	client.ActingAs(&maintainer).PostJSON("/updates/check", map[string]any{}).AssertOK()
	client.ActingAs(&maintainer).PostJSON("/updates/apply", map[string]any{}).AssertForbidden()

	// Owners/admins can apply updates.
	client.ActingAs(&owner).PostJSON("/updates/apply", map[string]any{}).AssertStatus(http.StatusAccepted)
	if !stub.applied {
		t.Fatal("expected updater.Apply to be called")
	}
}
