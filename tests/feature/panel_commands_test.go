package feature_test

import (
	"net/url"
	"testing"

	"app/tests"
)

func TestPanelRecoveryCommands(t *testing.T) {
	client := tests.New(t)

	client.Command("panel:version").AssertSuccessful()
	client.Command("setup:token").AssertSuccessful()
	client.Command("owner:create --email owner@example.test --password strong-password-1").AssertSuccessful()

	// Created owner can log in immediately through the web form.
	client.Post("/login", url.Values{
		"email":    {"owner@example.test"},
		"password": {"strong-password-1"},
	}).AssertRedirect("/")
	client.Get("/").AssertOK()
}
