package mcpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
)

type deployHookJSON struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token,omitempty"` // the URL is /api/hooks/deploy/<token>
}

// handleGetDeployHook tells whether the app's deploy webhook is on, with its token.
func (s *Server) handleGetDeployHook(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	token, err := s.store.AppDeployHook(r.Context(), a.ID)
	if err != nil {
		s.internal(w, "deploy hook", err)
		return
	}
	writeJSON(w, http.StatusOK, deployHookJSON{Enabled: token != "", Token: token})
}

// handleNewDeployHook turns the webhook on with a new token; an old URL stops working.
func (s *Server) handleNewDeployHook(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		s.internal(w, "deploy hook", err)
		return
	}
	token := hex.EncodeToString(b)
	if err := s.store.SetAppDeployHook(r.Context(), a.ID, token); err != nil {
		s.internal(w, "deploy hook", err)
		return
	}
	detail := "on"
	if a.DeployHook {
		detail = "new URL"
	}
	s.audit(r, "app.deploy_hook", "app", a.ID, a.Name, detail)
	writeJSON(w, http.StatusOK, deployHookJSON{Enabled: true, Token: token})
}

func (s *Server) handleDeleteDeployHook(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if err := s.store.SetAppDeployHook(r.Context(), a.ID, ""); err != nil {
		s.internal(w, "deploy hook", err)
		return
	}
	s.audit(r, "app.deploy_hook", "app", a.ID, a.Name, "off")
	writeJSON(w, http.StatusOK, deployHookJSON{})
}
