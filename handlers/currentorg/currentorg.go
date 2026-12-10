// Package currentorg switches the organisation the signed-in user acts in.
package currentorg

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/store"
	"app/teams"
)

type Choice struct {
	OrgID string `json:"org_id"`
}

func (f *Choice) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.OrgID, rule.Required))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Choice]()
	if err != nil {
		return web.Fail(err)
	}

	if err := teams.Switch(r, form.OrgID); errors.Is(err, store.ErrNotFound) {
		return web.Abortf(http.StatusForbidden, "You are not a member of this team.")
	} else if err != nil {
		return web.Fail(err)
	}

	inertia.ClearHistory(r)

	return web.RedirectRoute("dashboard")
}
