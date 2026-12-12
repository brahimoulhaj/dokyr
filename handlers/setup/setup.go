package setup

import (
	"errors"
	"log/slog"
	"net/http"

	laravelauth "go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/brand"
	"app/models"
	"app/services"
)

type Query struct {
	Token string `json:"token"`
}

type Input struct {
	Token    string `json:"token"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Token, rule.Required),
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required, rule.Min(account.MinPassword).Message(account.ErrWeakPassword.Error()), rule.Max(account.MaxPassword)),
	)
}

// RequireOwner sends guests to /setup until the first user exists.
type RequireOwner struct{}

func (RequireOwner) Handle(r *web.Request, next web.Next) *web.Response {
	if laravelauth.User[models.User](r) != nil {
		return next(r)
	}
	if r.URL.Path == "/setup" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return next(r)
	}

	required, err := services.Accounts(r).SetupRequired(r)
	if err != nil {
		return web.Fail(err)
	}
	if required {
		return web.RedirectRoute("setup")
	}

	return next(r)
}

func Create(r *web.Request) *web.Response {
	required, err := services.Accounts(r).SetupRequired(r)
	if err != nil {
		return web.Fail(err)
	}
	if !required {
		return web.RedirectRoute("login")
	}

	query, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("auth/Setup", inertia.Props{
		"token":          query.Token,
		"slug":           brand.Slug,
		"weak_passwords": account.MinPassword < 8,
	})
}

func Store(r *web.Request) *web.Response {
	required, err := services.Accounts(r).SetupRequired(r)
	if err != nil {
		return web.Fail(err)
	}
	if !required {
		return web.Abortf(http.StatusConflict, "%s", account.ErrSetupDone)
	}

	form, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "setup:" + r.IP()
	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("token", "Too many setup attempts. Please try again later."))
		}

		return web.Fail(err)
	}

	created, err := services.Accounts(r).CompleteSetup(r, form.Token, form.Email, form.Password)
	switch {
	case errors.Is(err, account.ErrSetupDone):
		return web.Abortf(http.StatusConflict, "%s", err)
	case errors.Is(err, account.ErrBadSetupToken):
		_ = rate.Hit(r, key, limit)

		return web.Invalid("token", err.Error())
	case errors.Is(err, account.ErrInvalidEmail):
		return web.Invalid("email", err.Error())
	case errors.Is(err, account.ErrWeakPassword):
		return web.Invalid("password", err.Error())
	case err != nil:
		return web.Fail(err)
	}
	_ = rate.Clear(r, key)

	user, err := model.Find[models.User](r, created.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := laravelauth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}
	slog.InfoContext(r, "owner created", "email", user.Email)

	return web.RedirectRoute("onboarding")
}
