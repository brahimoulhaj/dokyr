package streams

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"app/internal/executor"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func AppTerminal(w http.ResponseWriter, r *http.Request) {
	if !terminalOrigin(r) {
		http.Error(w, "Cross-origin terminal blocked.", http.StatusForbidden)
		return
	}
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "WebSocket upgrade required.", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	cols, _ := strconv.Atoi(q.Get("cols"))
	rows, _ := strconv.Atoi(q.Get("rows"))
	shell := q.Get("shell")
	if !terminalSize(cols, rows) || !executor.ValidShell(shell) {
		http.Error(w, "Invalid shell or terminal dimensions.", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	team, user := teams.FromContext(ctx), models.CurrentUser(ctx)
	if team == nil || user == nil || team.Suspended {
		http.Error(w, "Terminal access denied.", http.StatusForbidden)
		return
	}
	appID := r.PathValue("id")
	st := services.Store(ctx)
	if err := st.InOrg(ctx, store.KindApp, appID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "Could not load the app.", http.StatusInternalServerError)
		}
		return
	}
	app, err := st.GetApp(ctx, appID)
	if err != nil {
		http.Error(w, "Could not load the app.", http.StatusInternalServerError)
		return
	}
	runtime := services.From(ctx).Deployer
	if runtime == nil {
		http.Error(w, "Container terminal is unavailable.", http.StatusServiceUnavailable)
		return
	}
	if team.Role != models.Owner && team.Role != models.Admin {
		for _, mount := range app.Mounts {
			if mount.Type == "bind" || mount.Type == "volume" && store.ReservedVolumeName(mount.Source) {
				http.Error(w, "Only admins can open the terminal of an app with a host mount.", http.StatusForbidden)
				return
			}
		}
		paths, err := runtime.HostPaths(ctx, appID)
		if err != nil || len(paths) != 0 {
			http.Error(w, "A running container without host mounts is required.", http.StatusForbidden)
			return
		}
	}

	upgrader := websocket.Upgrader{CheckOrigin: terminalOrigin, HandshakeTimeout: 10 * time.Second}
	ws, err := upgrader.Upgrade(hijackWriter{w}, r, w.Header())
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(64 * 1024)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Hour)
	defer cancel()

	pty, err := runtime.OpenTerminal(ctx, appID, shell, uint(cols), uint(rows))
	if err != nil {
		slog.WarnContext(ctx, "open app terminal", "app_id", appID, "error", err)
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = ws.WriteJSON(map[string]string{"type": "error", "message": "Check that the container is running and the selected shell is installed."})
		return
	}
	defer pty.Close()

	audit := func(action string) {
		auditCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := st.AddEvent(auditCtx, store.Event{
			UserID: user.ID, Actor: user.Email, Action: "app.terminal." + action,
			TargetType: "app", TargetID: app.ID, TargetName: app.Name, Detail: shell,
		}); err != nil {
			slog.WarnContext(auditCtx, "record app terminal session", "error", err)
		}
	}
	audit("open")
	defer audit("close")
	bridgeTerminal(ctx, ws, pty, 0)
}

func terminalOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && (origin.Scheme == "http" || origin.Scheme == "https") &&
		strings.EqualFold(origin.Host, r.Host) && origin.User == nil
}

func terminalSize(cols, rows int) bool {
	return cols >= 2 && cols <= 500 && rows >= 1 && rows <= 300
}

type hijackWriter struct{ http.ResponseWriter }

func (w hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func bridgeTerminal(ctx context.Context, ws *websocket.Conn, pty executor.Terminal, idle time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = ws.Close(); _ = pty.Close() })
	defer stop()
	if err := ws.WriteJSON(map[string]string{"type": "ready"}); err != nil {
		return
	}

	var timer *time.Timer
	if idle > 0 {
		timer = time.AfterFunc(idle, func() {
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "idle"), time.Now().Add(time.Second))
			cancel()
		})
		defer timer.Stop()
	}
	// Wait for the client to render output before sending more.
	credits := make(chan struct{}, 8)
	for i := 0; i < cap(credits); i++ {
		credits <- struct{}{}
	}
	go func() {
		defer cancel()
		buf := make([]byte, 16384)
		for {
			select {
			case <-credits:
			case <-ctx.Done():
				return
			}
			n, err := pty.Read(buf)
			if n != 0 {
				_ = ws.SetWriteDeadline(time.Now().Add(15 * time.Second))
				if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		_ = ws.SetReadDeadline(time.Now().Add(time.Minute))
		kind, payload, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.BinaryMessage {
			if timer != nil && len(payload) > 0 {
				timer.Reset(idle)
			}
			if _, err := pty.Write(payload); err != nil {
				return
			}
			continue
		}
		var msg struct {
			Type string `json:"type"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if json.Unmarshal(payload, &msg) != nil {
			return
		}
		switch msg.Type {
		case "ack":
			select {
			case credits <- struct{}{}:
			default:
			}
		case "resize":
			if !terminalSize(msg.Cols, msg.Rows) {
				return
			}
			resize, done := context.WithTimeout(ctx, 5*time.Second)
			err := pty.Resize(resize, uint(msg.Cols), uint(msg.Rows))
			done()
			if err != nil {
				return
			}
		case "ping":
		default:
			return
		}
	}
}
