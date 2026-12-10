package models

import (
	"context"

	"go.laravel.com/auth"
)

type Role string

const (
	Owner      Role = "owner"
	Admin      Role = "admin"
	Maintainer Role = "maintainer"
)

// User is a row of the panel's users table, which the panel's own migrations create.
// Passwords are PBKDF2 hashes (internal/auth), not bcrypt, so logins check them with
// internal/auth rather than auth.Attempt.
type User struct {
	ID            string  `json:"id" db:",ulid"`
	Email         string  `json:"email"`
	PasswordHash  string  `json:"-"`
	Role          Role    `json:"role"`
	PlatformAdmin bool    `json:"platform_admin"`
	RememberToken *string `json:"-"`
	// The panel stores times as RFC 3339 text (see internal/store).
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string {
	return u.ID
}

func (u User) AuthPassword() string {
	return u.PasswordHash
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
