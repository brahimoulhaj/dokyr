package feature_test

import (
	"context"
	"net/http"
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/store"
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

func TestUpdatesAreThePlatformAdminsOnAMultiTenantPanel(t *testing.T) {
	client := tests.New(t)
	teamOwner := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.PlatformAdmin))
	stub := &stubUpdater{info: update.Info{Supported: true, Available: true, Latest: "1.0.0", Status: update.StatusIdle}}
	svc := services.From(client.Context())
	svc.MultiTenant, svc.Updater = true, stub

	client.ActingAs(&teamOwner).Get("/").AssertOK().AssertProp("updates", nil)
	client.ActingAs(&teamOwner).GetJSON("/updates").AssertForbidden()
	client.ActingAs(&teamOwner).PostJSON("/updates/check", map[string]any{}).AssertForbidden()
	client.ActingAs(&teamOwner).PostJSON("/updates/apply", map[string]any{}).AssertForbidden()
	client.ActingAs(&teamOwner).PatchJSON("/settings/general", map[string]any{"update_auto": true}).AssertForbidden()
	if stub.applied {
		t.Fatal("a team owner updated the server")
	}

	client.ActingAs(&admin).PostJSON("/updates/apply", map[string]any{}).AssertStatus(http.StatusAccepted)
	if !stub.applied {
		t.Fatal("the platform admin could not update")
	}
}

func TestUpdateCommand(t *testing.T) {
	client := tests.New(t)
	client.Command("update").AssertFailed().AssertErrorOutputContains("Docker socket")

	stub := &stubUpdater{info: update.Info{Version: "0.9.0", Image: "r/dokyr:0.9.0", Status: update.StatusIdle, Reason: "built on this host"}}
	services.From(client.Context()).Updater = stub
	client.Command("update").AssertFailed().AssertErrorOutputContains("built on this host")

	stub.info.Supported = true
	client.Command("update --yes").AssertSuccessful().AssertOutputContains("Up to date.")

	stub.info.Available, stub.info.Latest, stub.info.LatestImage = true, "1.0.0", "r/dokyr:1.0.0"
	client.Command("update --check").AssertSuccessful().AssertOutputContains("Available 1.0.0 (r/dokyr:1.0.0)")
	question := "Update now? The panel restarts; deployed apps keep running."
	client.Command("update", laraveltest.Answer(question, "no")).AssertSuccessful().AssertOutputContains("Not updated.")
	if stub.applied {
		t.Fatal("updated without a yes")
	}

	client.Command("update --yes").AssertSuccessful()
	if !stub.applied {
		t.Fatal("expected updater.Apply to be called")
	}
	events, err := services.Store(client.Context()).ListEvents(store.WithOrg(client.Context(), store.DefaultOrgID), 1)
	if err != nil || len(events) != 1 || events[0].Action != "panel.update" || events[0].Actor != "cli" {
		t.Fatalf("events = %+v, %v", events, err)
	}
}
