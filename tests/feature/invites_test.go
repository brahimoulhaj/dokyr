package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/account"
	"app/services"
	"app/tests"
)

func TestBadOrMissingInviteRendersAnErrorCard(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)

	client.Get("/invite").
		AssertOK().
		AssertInertia("auth/Invite").
		AssertProp("invite", nil)

	client.Get("/invite?token=nope").
		AssertOK().
		AssertInertia("auth/Invite").
		AssertProp("invite", nil)
}

func TestValidInviteShowsInvitedEmailAndRole(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	_, token, err := services.Accounts(client.Context()).Invite(client.Context(), owner.ID, "newbie@example.com", account.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	client.Get("/invite?token="+token).
		AssertOK().
		AssertInertia("auth/Invite").
		AssertProp("invite.email", "newbie@example.com").
		AssertProp("invite.role", "admin")
}

func TestAcceptingAnInviteCreatesTheUserAndSignsThemIn(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	_, token, err := services.Accounts(client.Context()).Invite(client.Context(), owner.ID, "member@example.com", account.RoleMaintainer)
	if err != nil {
		t.Fatal(err)
	}

	client.Post("/invite", url.Values{
		"token":    {token},
		"password": {"short"},
	}).AssertInvalid("password").AssertGuest()

	client.Post("/invite", url.Values{
		"token":    {token},
		"password": {"s3cret-pass"},
	}).AssertRedirect("/").AssertAuthenticated()

	client.Get("/").
		AssertOK().
		AssertProp("auth.user.email", "member@example.com").
		AssertProp("auth.user.role", "maintainer")

	// Invite is one-time: reusing it fails.
	tests.New(t).Post("/invite", url.Values{
		"token":    {token},
		"password": {"s3cret-pass"},
	}).AssertInvalid("token")
}

func TestAcceptingAnInviteWorksWhileAnotherUserIsSignedIn(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	_, token, err := services.Accounts(client.Context()).Invite(client.Context(), owner.ID, "second@example.com", account.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	logIn(client, owner.Email)
	client.Post("/invite", url.Values{
		"token":    {token},
		"password": {"s3cret-pass"},
	}).AssertRedirect("/")

	client.Get("/").
		AssertOK().
		AssertProp("auth.user.email", "second@example.com").
		AssertProp("auth.user.role", "admin")
}
