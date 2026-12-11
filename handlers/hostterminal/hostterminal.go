package hostterminal

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/handlers/passkeys"
	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

const defaultIdleMinutes = 30

type UnlockInput struct {
	Password string `json:"password"`
}

func Show(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	st := services.Store(r)
	off, _, err := st.GetSetting(r, store.SettingHostTermOff)
	if err != nil {
		return web.Fail(err)
	}
	user, _, err := st.GetSetting(r, store.SettingHostTermUsr)
	if err != nil {
		return web.Fail(err)
	}
	idle := defaultIdleMinutes
	if raw, ok, err := st.GetSetting(r, store.SettingHostTermIdle); err != nil {
		return web.Fail(err)
	} else if ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			idle = n
		}
	}

	hasPasskey, err := passkeys.HasPasskey(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"enabled":      off != "true",
		"user":         user,
		"idle_minutes": idle,
		"available":    false,
		"unlocked":     passkeys.HostUnlocked(r),
		"passkey":      hasPasskey,
	}).WithHeader("Cache-Control", "no-store")
}

func Unlock(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[UnlockInput]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	ok, err := auth.VerifyPassword(user.PasswordHash, in.Password)
	if err != nil || !ok {
		return web.JSON(map[string]string{
			"message": "the current password is incorrect",
		}).WithStatus(http.StatusUnauthorized)
	}

	passkeys.GrantHostUnlock(r)

	return web.NoContent()
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)

	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}
