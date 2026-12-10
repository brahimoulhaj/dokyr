package feature_test

import (
	"net/http"
	"net/url"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

func TestFreshInstallRedirectsGuestsToSetup(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect("/setup")
	client.Get("/login").AssertRedirect("/setup")
}

func TestSetupPageRendersWithAndWithoutToken(t *testing.T) {
	client := tests.New(t)

	client.Get("/setup").
		AssertOK().
		AssertInertia("auth/Setup").
		AssertProp("token", "").
		AssertProp("slug", "dokyr")

	client.Get("/setup?token=tok-123").
		AssertOK().
		AssertInertia("auth/Setup").
		AssertProp("token", "tok-123")
}

func TestSetupRejectsABadToken(t *testing.T) {
	client := tests.New(t)

	client.Post("/setup", url.Values{
		"token":    {"nope"},
		"email":    {"owner@example.com"},
		"password": {"s3cret-pass"},
	}).AssertInvalid("token").AssertGuest()
}

func TestSetupValidatesEmailAndPassword(t *testing.T) {
	client := tests.New(t)
	token, _, err := services.Accounts(client.Context()).IssueSetupToken(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	client.Post("/setup", url.Values{
		"token":    {token},
		"email":    {"not-an-email"},
		"password": {"s3cret-pass"},
	}).AssertInvalid("email").AssertGuest()

	client.Post("/setup", url.Values{
		"token":    {token},
		"email":    {"owner@example.com"},
		"password": {"short"},
	}).AssertInvalid("password").AssertGuest()
}

func TestSetupCreatesTheOwnerAndSignsThemIn(t *testing.T) {
	client := tests.New(t)
	token, _, err := services.Accounts(client.Context()).IssueSetupToken(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	client.Post("/setup", url.Values{
		"token":    {token},
		"email":    {"Owner@Example.com"},
		"password": {"s3cret-pass"},
	}).AssertRedirect("/onboarding").AssertAuthenticated()

	user, err := model.Query[models.User]().Where("email", "=", "owner@example.com").First(client.Context())
	if err != nil {
		t.Fatalf("expected owner row: %v", err)
	}
	if user.Role != models.Owner || !user.PlatformAdmin {
		t.Fatalf("expected owner + platform_admin, got role=%q platform_admin=%v", user.Role, user.PlatformAdmin)
	}

	client.Get("/").
		AssertOK().
		AssertProp("auth.user.email", "owner@example.com").
		AssertProp("auth.user.role", "owner")
}

func TestSetupIsClosedOnceAnOwnerExists(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Get("/setup").AssertRedirect("/login")
	client.ActingAs(&user).Get("/setup").AssertRedirect("/")

	client.Post("/setup", url.Values{
		"token":    {"anything"},
		"email":    {"other@example.com"},
		"password": {"s3cret-pass"},
	}).AssertStatus(http.StatusConflict)
}
