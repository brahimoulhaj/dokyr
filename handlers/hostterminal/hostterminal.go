package hostterminal

import (
	"context"
	"net/http"
	"strconv"
	"sync"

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

	cfg, err := Load(r)
	if err != nil {
		return web.Fail(err)
	}
	hasPasskey, err := passkeys.HasPasskey(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"enabled":      cfg.Enabled,
		"user":         cfg.User,
		"idle_minutes": cfg.IdleMinutes,
		"available":    services.From(r).HostTerminalImage != "",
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

	return team != nil && !team.Suspended && (team.Role == models.Owner || team.Role == models.Admin)
}

type Settings struct {
	Enabled     bool
	User        string
	IdleMinutes int
}

func Load(r context.Context) (Settings, error) {
	st := services.Store(r)
	off, _, err := st.GetSetting(r, store.SettingHostTermOff)
	if err != nil {
		return Settings{}, err
	}
	user, _, err := st.GetSetting(r, store.SettingHostTermUsr)
	if err != nil {
		return Settings{}, err
	}
	idle := defaultIdleMinutes
	if raw, ok, err := st.GetSetting(r, store.SettingHostTermIdle); err != nil {
		return Settings{}, err
	} else if ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 480 {
			idle = n
		}
	}

	return Settings{Enabled: off != "true", User: user, IdleMinutes: idle}, nil
}

// Sign-out must close every tab, including when sessions are cookie-backed.
var connections sync.Map

type connection struct {
	session string
	cancel  context.CancelFunc
}

func Track(session string, cancel context.CancelFunc) func() {
	c := &connection{session, cancel}
	connections.Store(c, true)
	return func() { connections.Delete(c) }
}

func Disconnect(session string) {
	connections.Range(func(key, value any) bool {
		c := key.(*connection)
		if c.session == session {
			c.cancel()
		}
		return true
	})
}
