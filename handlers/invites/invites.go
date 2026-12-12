package invites

import (
	"errors"
	"log/slog"

	laravelauth "go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/store"
	"app/models"
	"app/services"
)

type Query struct {
	Token string `json:"token"`
}

type Accept struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

func (f *Accept) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Token, rule.Required),
		rule.Field(&f.Password, rule.Required, rule.Min(account.MinPassword).Message(account.ErrWeakPassword.Error()), rule.Max(account.MaxPassword)),
	)
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}

	var invite any
	if inv, err := services.Accounts(r).InviteByToken(r, query.Token); err == nil {
		invite = inertia.Props{"email": inv.Email, "role": inv.Role}
	} else if !errors.Is(err, account.ErrBadInvite) {
		return web.Fail(err)
	}

	return inertia.Render("auth/Invite", inertia.Props{
		"token":          query.Token,
		"invite":         invite,
		"weak_passwords": account.MinPassword < 8,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Accept]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "invite:" + r.IP()
	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("token", "Too many attempts. Please try again later."))
		}

		return web.Fail(err)
	}

	created, err := services.Accounts(r).AcceptInvite(r, form.Token, form.Password)
	switch {
	case errors.Is(err, account.ErrBadInvite):
		_ = rate.Hit(r, key, limit)

		return web.Invalid("token", err.Error())
	case errors.Is(err, account.ErrWeakPassword):
		return web.Invalid("password", err.Error())
	case errors.Is(err, account.ErrEmailTaken):
		return web.Invalid("token", err.Error())
	case err != nil:
		return web.Fail(err)
	}
	_ = rate.Clear(r, key)

	if err := services.Store(r).AddEvent(r, store.Event{
		UserID:     created.ID,
		Actor:      created.Email,
		Action:     "user.join",
		TargetType: "user",
		TargetID:   created.ID,
		TargetName: created.Email,
		Detail:     created.Role,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "user.join", "error", err)
	}

	user, err := model.Find[models.User](r, created.ID)
	if err != nil {
		return web.Fail(err)
	}
	// Another account may have been signed in on this browser: drop its chosen team.
	r.Session().Forget("org")
	if err := laravelauth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)

	return web.RedirectRoute("dashboard")
}
