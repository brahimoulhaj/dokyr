package streams

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type idleTerminal struct{ *io.PipeReader }

func (idleTerminal) Write(b []byte) (int, error)              { return len(b), nil }
func (idleTerminal) Resize(context.Context, uint, uint) error { return nil }

func TestHostTerminalIdleClose(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.Close()
		defer reader.Close()
		bridgeTerminal(r.Context(), ws, idleTerminal{reader}, 100*time.Millisecond)
	}))
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	var message struct{ Type string }
	if err := ws.ReadJSON(&message); err != nil || message.Type != "ready" {
		t.Fatalf("expected ready, got %v, %v", message, err)
	}
	_, _, err = ws.ReadMessage()
	if !websocket.IsCloseError(err, 4001) {
		t.Fatalf("expected idle close, got %v", err)
	}
}
