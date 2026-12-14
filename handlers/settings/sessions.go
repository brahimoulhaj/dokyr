package settings

import (
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/handlers/hostterminal"
	"app/internal/auth"
	"app/models"
)

type device struct {
	ID           string
	IPAddress    *string
	UserAgent    *string
	LastActivity time.Time
}

func devices(r *web.Request, userID string) ([]device, error) {
	sc := config.From(r).Session
	if sc.Driver != "database" {
		return nil, nil
	}
	return db.Table(sc.Table).Select("id", "ip_address", "user_agent", "last_activity").Where("user_id", "=", userID).Where("last_activity", ">", date.Now(r).Add(-sc.Lifetime)).OrderByDesc("last_activity").Get[device](r)
}

func Sessions(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil || r.Header.Get("Authorization") != "" {
		return web.Abort(http.StatusForbidden)
	}
	rows, err := devices(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	current := r.Session().ID()
	out := []map[string]any{}
	seen := false
	for _, d := range rows {
		seen = seen || d.ID == current
		out = append(out, map[string]any{"id": auth.HashToken(d.ID), "current": d.ID == current, "ip_address": d.IPAddress, "user_agent": d.UserAgent, "last_used_at": d.LastActivity})
	}
	if !seen {
		out = append(out, map[string]any{"id": auth.HashToken(current), "current": true, "user_agent": r.UserAgent(), "last_used_at": date.Now(r)})
	}
	return web.JSON(out).WithHeader("Cache-Control", "no-store")
}

func RevokeSession(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil || r.Header.Get("Authorization") != "" {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[struct {
		Password string `json:"password"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if ok, err := auth.VerifyPassword(user.PasswordHash, in.Password); err != nil || !ok {
		return web.JSON(map[string]string{"message": "The current password is incorrect."}).WithStatus(403)
	}
	rows, err := devices(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	target := r.PathValue("id")
	for _, d := range rows {
		if d.ID == r.Session().ID() || target != "others" && auth.HashToken(d.ID) != target {
			continue
		}
		if _, err := db.Table(config.From(r).Session.Table).Where("user_id", "=", user.ID).Where("id", "=", d.ID).Delete(r); err != nil {
			return web.Fail(err)
		}
		hostterminal.Disconnect(d.ID)
	}
	return web.JSON(map[string]bool{"ok": true})
}
