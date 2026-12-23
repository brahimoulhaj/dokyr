package services

import (
	"strings"
	"testing"
)

func TestCommandName(t *testing.T) {
	for line, want := range map[string]string{
		"":                               "serve",
		"serve":                          "serve",
		"serve --port 9000":              "serve",
		"--port 9000":                    "serve",
		"-v":                             "serve",
		"serve --help":                   "help",
		"--help":                         "help",
		"queue:work":                     "queue:work",
		"-q queue:work":                  "queue:work",
		"--no-interaction update --yes":  "update",
		"owner:create --email a@b.test":  "owner:create",
		"user:reset-password --email=me": "user:reset-password",
	} {
		if got := commandName(strings.Fields(line)); got != want {
			t.Errorf("commandName(%q) = %q, want %q", line, got, want)
		}
	}
}
