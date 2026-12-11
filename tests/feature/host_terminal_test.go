package feature_test

import (
	"net/http"
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestHostTerminalRequiresAdminAndPasswordUnlock(t *testing.T) {
	client := tests.New(t)
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	// Guests are redirected to /login.
	client.Get("/host-terminal").AssertRedirect("/login")

	// Maintainers cannot inspect or unlock the host terminal.
	logIn(client, maintainer.Email)
	client.GetJSON("/host-terminal").AssertForbidden()
	client.PostJSON("/host-terminal/unlock", map[string]string{"password": "password"}).AssertForbidden()

	// Admins start locked, wrong password fails, right password unlocks the session.
	adminClient := tests.New(t)
	admin := adminClient.Create(factories.User.State(factories.Admin))
	logIn(adminClient, admin.Email)

	adminClient.GetJSON("/host-terminal").
		AssertOK().
		AssertJSON(map[string]any{
			"enabled":      true,
			"user":         "",
			"idle_minutes": 30,
			"available":    false,
			"unlocked":     false,
			"passkey":      false,
		})

	adminClient.PostJSON("/host-terminal/unlock", map[string]string{"password": "wrong"}).
		AssertStatus(http.StatusUnauthorized)

	adminClient.PostJSON("/host-terminal/unlock", map[string]string{"password": "password"}).
		AssertNoContent()

	adminClient.GetJSON("/host-terminal").
		AssertOK().
		AssertJSON(map[string]any{
			"enabled":      true,
			"user":         "",
			"idle_minutes": 30,
			"available":    false,
			"unlocked":     true,
			"passkey":      false,
		})
}
