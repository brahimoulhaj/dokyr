package mcpapi

import (
	"context"
	"net/http"
	"strings"

	"app/internal/notify"
	"app/internal/store"
)

type browserSessionKey struct{}

func withUser(ctx context.Context, user store.User) context.Context {
	return context.WithValue(ctx, userKey, user)
}

func (s *Server) ConfigureSettings(n *notify.Service, host bool) {
	s.notifier = n
	s.hostAvailable = host
}

// BrowserSettings exposes only the settings handlers registered on authenticated Laravel routes.
// The pattern is fixed by the route, never supplied by the client.
func (s *Server) BrowserSettings(pattern string, user store.User, sid string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := withUser(r.Context(), user)
		r = r.Clone(context.WithValue(ctx, browserSessionKey{}, sid))
		r.Pattern = pattern
		r.URL.Path = "/api/" + strings.TrimPrefix(r.URL.Path, "/settings/data/")
		w.Header().Set("Cache-Control", "no-store")
		if allowed(w, r, user) && s.scope(w, r) {
			s.settingsAction(pattern)(w, r)
		}
	}
}

func (s *Server) settingsAction(pattern string) http.HandlerFunc {
	switch pattern {
	case "GET /api/platform/dns/discover",
		"PUT /api/platform/dns/nameservers",
		"GET /api/platform/dns/logs",
		"GET /api/platform/dns",
		"PUT /api/platform/dns",
		"GET /api/platform/dns/zones",
		"POST /api/platform/dns/zones",
		"PATCH /api/platform/dns/zones",
		"POST /api/platform/dns/mail":
		if s.multiTenant {
			return platformOnly(ownerOnly(s.handlePowerDNS))
		}
		return ownerOnly(s.handlePowerDNS)
	case "GET /api/auth/me":
		return s.handleMe
	case "GET /api/orgs":
		return s.handleListOrgs
	case "GET /api/platform/orgs":
		return platformOnly(s.handlePlatformOrgs)
	case "PUT /api/platform/orgs/{id}/status":
		return platformOnly(s.handleSetOrgStatus)
	case "GET /api/auth/security":
		return s.handleSecuritySettings
	case "PUT /api/auth/github/config":
		return adminOnly(s.handleSaveGitHubLogin)
	case "DELETE /api/auth/github/link":
		return s.handleUnlinkGitHub
	case "POST /api/auth/passkeys/register/begin":
		return s.handleBeginPasskeyRegistration
	case "POST /api/auth/passkeys/register/finish":
		return s.handleFinishPasskeyRegistration
	case "DELETE /api/auth/passkeys/{id}":
		return s.handleDeletePasskey
	case "GET /api/users":
		return ownerOnly(s.handleListUsers)
	case "PATCH /api/users/{id}":
		return ownerOnly(s.handleUpdateUser)
	case "DELETE /api/users/{id}":
		return ownerOnly(s.handleDeleteUser)
	case "GET /api/invites":
		return ownerOnly(s.handleListInvites)
	case "POST /api/invites":
		return ownerOnly(s.handleCreateInvite)
	case "DELETE /api/invites/{id}":
		return ownerOnly(s.handleDeleteInvite)
	case "GET /api/invites/mail":
		return ownerOnly(s.handleInviteMail)
	case "POST /api/users/{id}/make-owner":
		return ownerOnly(s.handleTransferOwnership)
	case "GET /api/settings/panel":
		return s.handleGetPanelSettings
	case "PUT /api/settings/panel":
		return adminOnly(s.handlePutPanelSettings)
	case "GET /api/settings/panel/dns":
		return s.handlePanelDNS
	case "GET /api/settings/builds":
		return s.handleGetBuildSettings
	case "PUT /api/settings/builds":
		return adminOnly(s.handlePutBuildSettings)
	case "DELETE /api/settings/builds":
		return adminOnly(s.handleResetBuildSettings)
	case "PUT /api/updates/settings":
		return adminOnly(s.handleUpdateSettings)
	case "GET /api/s3-connections":
		return s.handleListS3
	case "POST /api/s3-connections":
		return s.handleAddS3
	case "POST /api/s3-connections/{id}/test":
		return s.handleTestS3
	case "DELETE /api/s3-connections/{id}":
		return s.handleDeleteS3
	case "GET /api/projects":
		return s.handleListProjects
	case "GET /api/databases":
		return s.handleListDatabases
	case "GET /api/projects/{id}/apps":
		return s.handleListApps
	case "GET /api/host/terminal/settings":
		return adminOnly(s.handleGetHostTerminalSettings)
	case "PUT /api/host/terminal/settings":
		return adminOnly(s.handlePutHostTerminalSettings)
	case "GET /api/notifications/kinds":
		return s.handleNotificationKinds
	case "GET /api/notification-channels":
		return s.handleListChannels
	case "POST /api/notification-channels":
		return adminOnly(s.handleCreateChannel)
	case "PUT /api/notification-channels/{id}":
		return adminOnly(s.handleUpdateChannel)
	case "DELETE /api/notification-channels/{id}":
		return adminOnly(s.handleDeleteChannel)
	case "POST /api/notification-channels/{id}/test":
		return adminOnly(s.handleTestChannel)
	case "GET /api/alert-rules":
		return s.handleListRules
	case "POST /api/alert-rules":
		return s.handleCreateRule
	case "PUT /api/alert-rules/{id}":
		return s.handleUpdateRule
	case "DELETE /api/alert-rules/{id}":
		return s.handleDeleteRule
	default:
		if action, ok := s.resourceActions()[pattern]; ok {
			return action
		}
		return http.NotFound
	}
}
