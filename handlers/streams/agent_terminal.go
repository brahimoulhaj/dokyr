package streams

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	"app/internal/executor"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

func AgentTerminal(w http.ResponseWriter, r *http.Request) {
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
	st, id := services.Store(ctx), r.PathValue("id")
	if err := st.InOrg(ctx, store.KindAgent, id); errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		http.Error(w, "Could not load the agent.", http.StatusInternalServerError)
		return
	}
	agent, err := st.GetAgentInstance(ctx, id)
	if err != nil {
		http.Error(w, "Could not load the agent.", http.StatusInternalServerError)
		return
	}
	runtime := services.From(ctx).Agents
	if runtime == nil {
		http.Error(w, "Container terminal is unavailable.", http.StatusServiceUnavailable)
		return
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

	pty, err := runtime.OpenTerminal(ctx, id, shell, uint(cols), uint(rows))
	if err != nil {
		slog.WarnContext(ctx, "open agent terminal", "agent_id", id, "error", err)
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = ws.WriteJSON(map[string]string{"type": "error", "message": "Cannot open shell. Check the agent container is running and the selected shell is installed."})
		return
	}
	defer pty.Close()

	audit := func(action string) {
		auditCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := st.AddEvent(auditCtx, store.Event{
			UserID: user.ID, Actor: user.Email, Action: "agent.terminal." + action,
			TargetType: "agent", TargetID: agent.ID, TargetName: agent.Name, Detail: shell,
		}); err != nil {
			slog.WarnContext(auditCtx, "record agent terminal session", "error", err)
		}
	}
	audit("open")
	defer audit("close")
	bridgeTerminal(ctx, ws, pty, 0)
}
