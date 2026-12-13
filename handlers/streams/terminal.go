package streams

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/session"
	"go.laravel.com/web"

	"app/handlers/hostterminal"
	"app/handlers/passkeys"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

// HostTerminal guards the interactive host-shell WebSocket route.
// Admins must unlock the host terminal via password or passkey before upgrading.
func HostTerminal(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || team.Suspended || models.CurrentUser(r) == nil || r.Header.Get("Authorization") != "" || (team.Role != models.Owner && team.Role != models.Admin) {
		return web.Abort(http.StatusForbidden)
	}
	if !passkeys.HostUnlocked(r) {
		return web.JSON(map[string]string{
			"error":   "host_locked",
			"message": "unlock the host terminal before connecting",
		}).WithStatus(http.StatusForbidden)
	}

	svc := services.From(r)
	if svc.MultiTenant || svc.Executor == nil || svc.HostTerminalImage == "" {
		return web.Abort(http.StatusServiceUnavailable)
	}
	if !terminalOrigin(r.Request) {
		return web.Abort(http.StatusForbidden)
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if !websocket.IsWebSocketUpgrade(r.Request) || !terminalSize(cols, rows) {
		return web.Abort(http.StatusBadRequest)
	}
	cfg, err := hostterminal.Load(r)
	if err != nil {
		return web.Fail(err)
	}
	if !cfg.Enabled {
		return web.Abort(http.StatusForbidden)
	}
	user := models.CurrentUser(r)
	sid := r.Session().ID()
	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upgrader := websocket.Upgrader{CheckOrigin: terminalOrigin, HandshakeTimeout: 10 * time.Second}
		ws, err := upgrader.Upgrade(hijackWriter{w}, req, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(64 * 1024)
		ctx, cancel := context.WithTimeout(req.Context(), min(8*time.Hour, config.From(req.Context()).Session.Lifetime))
		defer cancel()
		defer hostterminal.Track(sid, cancel)()
		st := services.Store(ctx)
		go monitorHost(ctx, cancel, sid, user.ID, team.ID, cfg)
		pty, err := svc.Executor.OpenHostTerminal(ctx, svc.HostTerminalImage, cfg.User, uint(cols), uint(rows))
		if err != nil {
			slog.WarnContext(ctx, "open host terminal", "error", err)
			_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_ = ws.WriteJSON(map[string]string{"type": "error", "message": "Cannot open a shell on the host."})
			return
		}
		defer pty.Close()
		audit := func(action string) {
			logCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			if err := st.AddEvent(logCtx, store.Event{UserID: user.ID, Actor: user.Email, Action: "host.terminal." + action, TargetType: "host", TargetName: "host", Detail: "as " + cmp.Or(cfg.User, "root")}); err != nil {
				slog.WarnContext(logCtx, "record host terminal session", "error", err)
			}
		}
		audit("open")
		defer audit("close")
		bridgeTerminal(ctx, ws, pty, time.Duration(cfg.IdleMinutes)*time.Minute)
	}))(r)
}

func monitorHost(ctx context.Context, cancel context.CancelFunc, sid, userID, teamID string, cfg hostterminal.Settings) {
	defer cancel()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	sc := config.From(ctx).Session
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if sc.Driver == "database" {
				sessions := session.NewDatabaseStore(db.From(ctx), sc.Table, sc.Lifetime)
				if data, err := sessions.Read(ctx, sid); err != nil || len(data) == 0 {
					return
				}
			}
			current, err := services.Store(ctx).GetUserByID(ctx, userID)
			if err != nil {
				return
			}
			actor, _, err := services.Accounts(ctx).ActAs(ctx, current, teamID)
			settings, loadErr := hostterminal.Load(ctx)
			if err != nil || actor.Suspended || (actor.Role != "admin" && actor.Role != "owner") || loadErr != nil || settings != cfg {
				return
			}
		}
	}
}
