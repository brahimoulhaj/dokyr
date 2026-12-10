package commands

import (
	"context"
	"flag"
	"fmt"

	"go.laravel.com/console"

	"app/services"
)

// ResetPassword sets a user's password using the panel's PBKDF2 hash and invalidates
// every active session and API token for that account.
type ResetPassword struct {
	email    string
	password string
}

func (*ResetPassword) Name() string { return "user:reset-password" }
func (*ResetPassword) Description() string {
	return "Reset a user's password (PBKDF2) and sign them out everywhere"
}

func (cmd *ResetPassword) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.email, "email", "", "Email of the user to reset (defaults to the first owner)")
	flags.StringVar(&cmd.password, "password", "", "New password (prompted if omitted)")
}

func (cmd *ResetPassword) Run(ctx context.Context, c *console.Console) error {
	password := cmd.password
	if password == "" {
		var err error
		password, err = c.Secret(ctx, "New password")
		if err != nil {
			return err
		}
	}

	user, err := services.Accounts(ctx).ResetPassword(ctx, cmd.email, password)
	if err != nil {
		return fmt.Errorf("reset password: %w", err)
	}

	c.Successf("Password reset for %s; all sessions and API tokens have been invalidated.", user.Email)

	return nil
}
