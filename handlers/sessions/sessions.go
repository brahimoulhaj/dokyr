package sessions

import (
	"errors"
	"log/slog"
	"strings"

	laravelauth "go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/hostterminal"
	"app/internal/auth"
	"app/models"
	"app/services"
	"app/support/authflow"
)

type LoginQuery struct {
	AuthError string `json:"auth_error"`
}

type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

func Create(r *web.Request) *web.Response {
	query, err := r.Query[LoginQuery]()
	if err != nil {
		return web.Fail(err)
	}

	_, originErr := authflow.Origin(r)
	cfg, err := services.Store(r).GitHubLoginConfig(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("auth/Login", inertia.Props{
		"passkeys":   originErr == nil,
		"github":     originErr == nil && cfg.ClientID != "" && cfg.ClientSecret != "",
		"auth_error": query.AuthError,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()
	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("email", "Too many login attempts. Please try again later."))
		}

		return web.Fail(err)
	}

	user, err := check(r, &form)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		_ = rate.Hit(r, key, limit)
		slog.InfoContext(r, "failed login", "email", form.Email)

		return web.Invalid("email", "These credentials do not match our records.")
	}
	_ = rate.Clear(r, key)

	if err := laravelauth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}

	return laravelauth.RedirectIntendedRoute("dashboard")
}

func Destroy(r *web.Request) *web.Response {
	hostterminal.Disconnect(r.Session().ID())
	if err := laravelauth.Logout(r); err != nil {
		return web.Fail(err)
	}

	inertia.ClearHistory(r)

	return web.RedirectRoute("login")
}

// dummyHash keeps a login's timing the same whether or not the email exists.
var dummyHash, _ = auth.HashPassword("dummy-password-for-timing")

// check returns the user whose email and password match, or nil. The panel's users have
// PBKDF2 hashes, which Laravel's bcrypt-based auth.Validate cannot read.
func check(r *web.Request, form *Login) (*models.User, error) {
	found, err := model.Query[models.User]().Where("email", "=", form.Email).First(r)
	user, err := laravelauth.Found(&found, err)
	if err != nil {
		return nil, err
	}
	if user == nil {
		_, _ = auth.VerifyPassword(dummyHash, form.Password)

		return nil, nil
	}

	ok, err := auth.VerifyPassword(user.PasswordHash, form.Password)
	if err != nil || !ok {
		return nil, err
	}

	return user, nil
}
