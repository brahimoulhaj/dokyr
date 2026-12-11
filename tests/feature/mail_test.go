package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestMailPageAndAdminOnlyOperations(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	client.Get("/mail").AssertRedirect("/login")

	client.ActingAs(&maintainer).Get("/mail").AssertOK().AssertInertia("Mail")
	client.ActingAs(&maintainer).GetJSON("/mail/server/operation").AssertForbidden()
	client.ActingAs(&maintainer).Get("/mail/server/operation/log").AssertForbidden()

	client.ActingAs(&admin).GetJSON("/mail/server/operation").AssertOK()
	client.ActingAs(&admin).Get("/mail/server/operation/log").AssertOK()
}
