package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestGuestsAreSentToTheLoginPage(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)

	client.Get("/").AssertRedirect("/login")
	client.Get("/login").AssertOK()
}

func TestUsersLogInWithTheirPanelPassword(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertRedirect("/").
		AssertAuthenticatedAs(&user)

	client.Get("/").AssertOK()
}

func TestEmailsMatchWhateverTheirCase(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {strings.ToUpper(user.Email)}, "password": {"password"}}).
		AssertAuthenticatedAs(&user)
}

func TestAWrongPasswordIsRejected(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong"}}).
		AssertInvalid("email").
		AssertGuest()
}

func TestAnUnknownEmailIsRejected(t *testing.T) {
	client := tests.New(t)

	client.Post("/login", url.Values{"email": {"nobody@example.com"}, "password": {"password"}}).
		AssertInvalid("email").
		AssertGuest()
}

func TestLoggedInUsersSkipTheLoginPage(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/login").AssertRedirect("/")
}

func TestUsersLogOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertAuthenticated()

	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
	client.Get("/").AssertRedirect("/login")
}

func TestRedirectsPreserveHTTPSBehindALocalProxy(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	res := client.WithoutRedirects().
		WithIP("127.0.0.1").
		WithHeader("X-Forwarded-Proto", "https").
		Post("/login", url.Values{"email": {user.Email}, "password": {"password"}})

	res.AssertStatus(302)
	if got := res.Header.Get("Location"); !strings.HasPrefix(got, "https://") {
		t.Fatalf("expected https redirect behind loopback proxy, got %q", got)
	}

	untrusted := tests.New(t).WithoutRedirects().
		WithIP("192.0.2.1").
		WithHeader("X-Forwarded-Proto", "https").
		Get("/")

	untrusted.AssertStatus(302)
	if got := untrusted.Header.Get("Location"); !strings.HasPrefix(got, "http://") {
		t.Fatalf("expected untrusted peer X-Forwarded-Proto to be ignored, got %q", got)
	}
}
