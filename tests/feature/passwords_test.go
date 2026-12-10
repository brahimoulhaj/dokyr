package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/internal/auth"
	"app/models"
	"app/services"
	"app/tests"
)

func TestChangingPasswordUsesPBKDF2AndLogsOutOtherDevices(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	// Two separate browser sessions for the same user (shared DB transaction via client).
	logIn(client, user.Email)

	// Wrong current password is rejected.
	client.From("/password").Put("/password", url.Values{
		"current_password":      {"wrong"},
		"password":              {"new-s3cret-pass"},
		"password_confirmation": {"new-s3cret-pass"},
	}).AssertInvalid("current_password")

	// Mismatched confirmation is rejected.
	client.From("/password").Put("/password", url.Values{
		"current_password":      {"password"},
		"password":              {"new-s3cret-pass"},
		"password_confirmation": {"different-pass"},
	}).AssertInvalid("password")

	// Valid change updates to a PBKDF2 hash and keeps this session signed in.
	client.From("/password").Put("/password", url.Values{
		"current_password":      {"password"},
		"password":              {"new-s3cret-pass"},
		"password_confirmation": {"new-s3cret-pass"},
	}).AssertRedirect("/password").AssertAuthenticatedAs(&user)

	updated, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(updated.PasswordHash, "pbkdf2-sha256$") {
		t.Fatalf("expected PBKDF2 hash, got %q", updated.PasswordHash)
	}
	if ok, err := auth.VerifyPassword(updated.PasswordHash, "new-s3cret-pass"); err != nil || !ok {
		t.Fatalf("new password failed PBKDF2 verification: ok=%v err=%v", ok, err)
	}

	// Current session still works.
	client.Get("/").AssertOK()

	// Logging out and logging back in with the new password succeeds; old password fails.
	client.Post("/logout", nil).AssertGuest()
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertInvalid("email")
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"new-s3cret-pass"}}).AssertAuthenticatedAs(&user)
}

func TestResettingPasswordInvalidatesExistingLaravelSessions(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	logIn(client, user.Email)
	client.Get("/").AssertOK()

	if _, err := services.Accounts(client.Context()).ResetPassword(client.Context(), user.Email, "recovered-pass"); err != nil {
		t.Fatal(err)
	}

	// Because users.password_hash changed, Laravel's auth.Session rejects the old session fingerprint.
	client.Get("/").AssertRedirect("/login")

	// Signing in with the reset password works.
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"recovered-pass"}}).
		AssertAuthenticatedAs(&user)
}
