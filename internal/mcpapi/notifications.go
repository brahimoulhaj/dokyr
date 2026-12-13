package mcpapi

import (
	"app/internal/notify"
	"app/internal/store"
	"errors"
	"net/http"
	"strings"
)

type channelJSON struct {
	store.NotificationChannel
	Config map[string]any `json:"config"`
}

func toChannelJSON(c store.NotificationChannel) channelJSON {
	return channelJSON{NotificationChannel: c, Config: notify.Public(c.Kind, c.Config)}
}

func (s *Server) notifyError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, notify.ErrInvalid) {
		invalid(w, strings.TrimPrefix(err.Error(), notify.ErrInvalid.Error()+": "))
		return true
	}
	return s.storeError(w, "notification channel", err, "a channel with this name already exists")
}

func (s *Server) handleNotificationKinds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"kinds": notify.Kinds, "events": notify.Events})
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListNotificationChannels(r.Context())
	if s.storeError(w, "list notification channels", err, "") {
		return
	}
	out := make([]channelJSON, 0, len(list))
	for _, c := range list {
		out = append(out, toChannelJSON(c))
	}
	writeJSON(w, 200, out)
}

type channelInput struct {
	Name   string            `json:"name"`
	Kind   string            `json:"kind"`
	Config map[string]string `json:"config"`
}

func (in *channelInput) name() (string, bool) {
	n := strings.TrimSpace(in.Name)
	return n, n != "" && len(n) <= 64
}

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAlertRules(r.Context())
	if s.storeError(w, "list alert rules", err, "") {
		return
	}
	writeJSON(w, 200, list)
}
