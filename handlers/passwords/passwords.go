package passwords

import (
	"errors"

	laravelauth "go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/auth"
	"app/models"
	"app/services"
)

type UpdateInput struct {
	CurrentPassword      string `json:"current_password"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CurrentPassword, rule.Required),
		rule.Field(&f.Password, rule.Required, rule.Min(account.MinPassword).Message(account.ErrWeakPassword.Error()), rule.Max(account.MaxPassword), rule.Confirmed),
	)
}

func Edit(r *web.Request) *web.Response {
	return inertia.Render("auth/Password", inertia.Props{
		"weak_passwords": account.MinPassword < 8,
	})
}

// Update changes the signed-in user's password using the panel's PBKDF2 format (never
// auth.UpdatePassword's bcrypt). Changing the stored hash invalidates every other
// browser session, while re-logging in refreshes this session's fingerprint.
func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	limit := rate.PerMinute(5)
	key := "password:" + user.ID + "|" + r.IP()
	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("current_password", "Too many attempts. Please try again later."))
		}

		return web.Fail(err)
	}

	ok, err := auth.VerifyPassword(user.PasswordHash, form.CurrentPassword)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		_ = rate.Hit(r, key, limit)

		return web.Invalid("current_password", "The current password is incorrect.")
	}
	_ = rate.Clear(r, key)

	hash, err := auth.HashPassword(form.Password)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.Store(r).UpdateUserPassword(r, user.ID, hash); err != nil {
		return web.Fail(err)
	}

	fresh, err := model.Find[models.User](r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := laravelauth.Login(r, &fresh, false); err != nil {
		return web.Fail(err)
	}
	r.Session().DestroyOtherSessions(fresh.ID)

	return web.Back().With("status", "password-updated")
}
