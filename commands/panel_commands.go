package commands

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/internal/brand"
	"app/services"
)

// SetupToken issues a one-time setup link (15 minutes) for a fresh panel.
type SetupToken struct{}

func (*SetupToken) Name() string        { return "setup:token" }
func (*SetupToken) Description() string { return "Print a one-time setup link for a fresh panel" }

func (*SetupToken) Run(ctx context.Context, c *console.Console) error {
	tok, expires, err := services.Accounts(ctx).IssueSetupToken(ctx)
	if err != nil {
		return fmt.Errorf("issue setup token: %w", err)
	}
	base := strings.TrimRight(config.From(ctx).App.URL, "/")
	c.Infof("%s/setup?token=%s (expires %s)", base, tok, expires.UTC().Format("15:04:05 UTC"))
	return nil
}

// OwnerCreate creates an owner account using PBKDF2 password hashing.
type OwnerCreate struct {
	email    string
	password string
}

func (*OwnerCreate) Name() string        { return "owner:create" }
func (*OwnerCreate) Description() string { return "Create an owner account (PBKDF2)" }

func (cmd *OwnerCreate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.email, "email", "", "Owner email address")
	flags.StringVar(&cmd.password, "password", "", "Owner password (prompted if omitted)")
}

func (cmd *OwnerCreate) Run(ctx context.Context, c *console.Console) error {
	if strings.TrimSpace(cmd.email) == "" {
		return fmt.Errorf("--email is required")
	}
	password := cmd.password
	if password == "" {
		var err error
		password, err = c.Secret(ctx, "Password")
		if err != nil {
			return err
		}
	}
	u, err := services.Accounts(ctx).CreateOwner(ctx, cmd.email, password)
	if err != nil {
		return fmt.Errorf("create owner: %w", err)
	}
	c.Successf("Owner account created for %s", u.Email)
	return nil
}

// PanelVersion prints the panel's brand name and build version.
type PanelVersion struct{}

func (*PanelVersion) Name() string        { return "panel:version" }
func (*PanelVersion) Description() string { return "Print the panel name and build version" }

func (*PanelVersion) Run(_ context.Context, c *console.Console) error {
	c.Infof("%s %s", brand.Name, brand.Version)
	return nil
}
