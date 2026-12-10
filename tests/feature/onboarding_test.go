package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestOnboardingRequiresAuthentication(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)

	client.Get("/onboarding").AssertRedirect("/login")
}

func TestOnboardingClampsStepAndRecordsCompletion(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/onboarding").
		AssertOK().
		AssertInertia("Onboarding").
		AssertProp("step", 0).
		AssertProp("completed", false)

	client.ActingAs(&user).Get("/onboarding?step=99").
		AssertOK().
		AssertProp("step", 4)

	client.ActingAs(&user).Get("/onboarding?step=-3").
		AssertOK().
		AssertProp("step", 0)

	// Completing onboarding stores SettingOnboarded and redirects safely.
	client.ActingAs(&user).Post("/onboarding/complete", url.Values{"to": {"/projects"}}).
		AssertRedirect("/projects")

	_, done, err := services.Store(client.Context()).GetSetting(client.Context(), store.SettingOnboarded)
	if err != nil || !done {
		t.Fatalf("expected SettingOnboarded to be set, done=%v err=%v", done, err)
	}

	// Open redirects are ignored and fall back to dashboard.
	client.ActingAs(&user).Post("/onboarding/complete", url.Values{"to": {"https://evil.example"}}).
		AssertRedirect("/")

	client.ActingAs(&user).Get("/onboarding").
		AssertOK().
		AssertProp("completed", true)
}
