package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"runtime"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/notify"
	"app/internal/proxy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
	"app/teams"
)

const createdInviteSessionKey = "created_invite_link"

type GeneralInput struct {
	PanelDomain string `json:"panel_domain"`
	ACMEEmail   string `json:"acme_email"`
	UpdateAuto  bool   `json:"update_auto"`
}

const (
	maxConcurrentBuilds = 16
	minBuildMemoryMB    = 256
)

type BuildsInput struct {
	CPUs       float64 `json:"cpus"`
	MemoryMB   int64   `json:"memory_mb"`
	Concurrent *int    `json:"concurrent"`
}

func (f *BuildsInput) Rules() validation.Rules {
	cores := runtime.NumCPU()
	return validation.For(f,
		rule.Field(&f.Concurrent, rule.Func(func(_ context.Context, field validation.Field) error {
			if f.Concurrent != nil && (*f.Concurrent < 1 || *f.Concurrent > maxConcurrentBuilds) {
				return field.Fail(fmt.Sprintf("concurrent must be between 1 and %d", maxConcurrentBuilds))
			}
			return nil
		})),
		rule.Field(&f.CPUs, rule.Func(func(_ context.Context, field validation.Field) error {
			switch {
			case math.IsNaN(f.CPUs) || f.CPUs < 0 || f.CPUs > float64(cores):
				return field.Fail(fmt.Sprintf("cpus must be between 0 (no cap) and %d, the cores of this server", cores))
			case f.CPUs > 0 && f.CPUs < 0.1:
				return field.Fail("cpus must be at least 0.1, or 0 for no cap")
			}
			return nil
		})),
		rule.Field(&f.MemoryMB, rule.Func(func(_ context.Context, field validation.Field) error {
			if f.MemoryMB < 0 || (f.MemoryMB > 0 && f.MemoryMB < minBuildMemoryMB) {
				return field.Fail(fmt.Sprintf("memory_mb must be 0 (no cap) or at least %d", minBuildMemoryMB))
			}
			return nil
		})),
	)
}

type InviteInput struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

func (f *InviteInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required.Message(account.ErrInvalidEmail.Error()), rule.Email.Message(account.ErrInvalidEmail.Error())),
		rule.Field(&f.Role, rule.Required.Message(account.ErrInvalidRole.Error()), rule.In(account.RoleAdmin, account.RoleMaintainer).Message(account.ErrInvalidRole.Error())),
	)
}

type OrgInput struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (f *OrgInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required.Message(orgNameMessage), rule.Max(80).Message(orgNameMessage)),
	)
}

const orgNameMessage = "the name must have 1 to 80 characters"

var slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)

// slugFor turns a name into lower case letters, digits and single hyphens.
func slugFor(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

const channelNameMessage = "enter a name of at most 64 characters"

type ChannelInput struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

func (f *ChannelInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required.Message(channelNameMessage), rule.Max(64).Message(channelNameMessage)),
		rule.Field(&f.Kind, rule.Required.Message("unknown channel type"), rule.In("webhook", "slack", "discord").Message("unknown channel type")),
	)
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

func isOwner(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && team.Role == models.Owner
}

func Show(r *web.Request) *web.Response {
	st := services.Store(r)
	user := models.CurrentUser(r)
	team := teams.FromContext(r)

	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	if tab == "" {
		tab = "general"
	}
	if tab == "users" && !isOwner(r) {
		tab = "general"
	}

	panelDomain, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return web.Fail(err)
	}
	acmeEmail, _, err := st.GetSetting(r, store.SettingACMEEmail)
	if err != nil {
		return web.Fail(err)
	}
	updateAutoRaw, _, err := st.GetSetting(r, store.SettingUpdateAuto)
	if err != nil {
		return web.Fail(err)
	}

	buildLimits, err := st.GetBuildLimits(r, store.BuildLimits{Concurrent: 1})
	if err != nil {
		return web.Fail(err)
	}

	var rpID string
	if origin, err := authflow.Origin(r); err == nil {
		if parsed, perr := url.Parse(origin); perr == nil {
			rpID = parsed.Hostname()
		}
	}
	rawPasskeys, err := st.Passkeys(r, user.ID, rpID)
	if err != nil {
		return web.Fail(err)
	}
	passkeys := make([]inertia.Props, len(rawPasskeys))
	for i, pk := range rawPasskeys {
		passkeys[i] = inertia.Props{
			"id":           pk.ID,
			"name":         pk.Name,
			"last_used_at": pk.LastUsedAt,
			"created_at":   pk.CreatedAt,
		}
	}

	ghIdentity, err := st.GitHubIdentity(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	var githubLogin any
	if ghIdentity != nil {
		githubLogin = inertia.Props{
			"login":      ghIdentity.Login,
			"created_at": ghIdentity.CreatedAt,
		}
	}

	users := []inertia.Props{}
	invites := []inertia.Props{}
	if isOwner(r) {
		rawUsers, err := st.ListUsers(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, u := range rawUsers {
			users = append(users, inertia.Props{
				"id":         u.ID,
				"email":      u.Email,
				"role":       u.Role,
				"created_at": u.CreatedAt,
			})
		}
		rawInvites, err := st.ListInvites(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, inv := range rawInvites {
			invites = append(invites, inertia.Props{
				"id":         inv.ID,
				"email":      inv.Email,
				"role":       inv.Role,
				"expires_at": inv.ExpiresAt,
				"created_at": inv.CreatedAt,
			})
		}
	}

	orgs := []inertia.Props{}
	if team != nil {
		for _, o := range team.Orgs {
			orgs = append(orgs, inertia.Props{
				"id":     o.ID,
				"name":   o.Name,
				"slug":   o.Slug,
				"status": o.Status,
			})
		}
	}

	s3Conns, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}

	rawChannels, err := st.ListNotificationChannels(r)
	if err != nil {
		return web.Fail(err)
	}
	channels := make([]inertia.Props, len(rawChannels))
	for i, ch := range rawChannels {
		channels[i] = inertia.Props{
			"id":         ch.ID,
			"name":       ch.Name,
			"kind":       ch.Kind,
			"last_error": ch.LastError,
			"created_at": ch.CreatedAt,
		}
	}

	rawRules, err := st.ListAlertRules(r)
	if err != nil {
		return web.Fail(err)
	}
	rules := make([]inertia.Props, len(rawRules))
	for i, rl := range rawRules {
		rules[i] = inertia.Props{
			"id":         rl.ID,
			"event":      rl.Event,
			"channel_id": rl.ChannelID,
			"enabled":    rl.Enabled,
		}
	}

	createdInvite, _ := r.Session().Pull[string](createdInviteSessionKey)

	return inertia.Render("Settings", inertia.Props{
		"tab": tab,
		"general": inertia.Props{
			"panel_domain": panelDomain,
			"acme_email":   acmeEmail,
			"update_auto":  updateAutoRaw == "true",
		},
		"builds":         buildLimits,
		"passkeys":       passkeys,
		"github":         githubLogin,
		"users":          users,
		"invites":        invites,
		"created_invite": createdInvite,
		"orgs":           orgs,
		"s3_connections": s3Conns,
		"channels":       channels,
		"alert_rules":    rules,
	})
}

func UpdateGeneral(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[GeneralInput]()
	if err != nil {
		return web.Fail(err)
	}

	domain := strings.ToLower(strings.TrimSpace(form.PanelDomain))
	acmeEmail := strings.TrimSpace(form.ACMEEmail)
	if domain != "" && proxy.ValidHost(domain) != nil {
		return web.Invalid("panel_domain", "domain must be a hostname like panel.example.com")
	}
	if acmeEmail != "" {
		if a, err := mail.ParseAddress(acmeEmail); err != nil || a.Address != acmeEmail {
			return web.Invalid("acme_email", "acme_email must be an email address")
		}
	}

	st := services.Store(r)
	if domain != "" {
		if taken, err := st.HostRouted(r, domain); err != nil {
			return web.Fail(err)
		} else if taken {
			return web.Invalid("panel_domain", "this hostname is already used by an app")
		}
		if registry, err := st.GetRegistrySettings(r); err != nil {
			return web.Fail(err)
		} else if domain == registry.Domain {
			return web.Invalid("panel_domain", "this hostname is the built-in registry's domain")
		}
	}
	if err := st.SetSetting(r, store.SettingPanelDomain, domain); err != nil {
		return web.Fail(err)
	}
	if err := st.SetSetting(r, store.SettingACMEEmail, acmeEmail); err != nil {
		return web.Fail(err)
	}
	autoVal := "false"
	if form.UpdateAuto {
		autoVal = "true"
	}
	if err := st.SetSetting(r, store.SettingUpdateAuto, autoVal); err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Proxy != nil {
		_ = svc.Proxy.Apply(r)
	}

	return web.Redirect("/settings?tab=general")
}

func UpdateBuilds(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[BuildsInput]()
	if err != nil {
		return web.Fail(err)
	}

	limits := store.BuildLimits{CPUs: math.Round(form.CPUs*100) / 100, MemoryMB: form.MemoryMB}
	if form.Concurrent != nil {
		limits.Concurrent = *form.Concurrent
	}
	st := services.Store(r)
	if err := st.SetBuildLimits(r, limits); err != nil {
		return web.Fail(err)
	}
	if svc := services.From(r); svc != nil && svc.Deployer != nil {
		if saved, err := st.GetBuildLimits(r, store.BuildLimits{Concurrent: 1}); err == nil {
			svc.Deployer.SetMaxBuilds(saved.Concurrent)
		}
	}

	return web.Redirect("/settings?tab=builds")
}

func InviteUser(r *web.Request) *web.Response {
	if !isOwner(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[InviteInput]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	inv, token, err := services.Accounts(r).Invite(r, user.ID, strings.TrimSpace(form.Email), form.Role)
	if errors.Is(err, account.ErrInvalidEmail) || errors.Is(err, account.ErrInvalidRole) {
		return web.Invalid("email", err.Error())
	}
	if errors.Is(err, account.ErrEmailTaken) || errors.Is(err, store.ErrConflict) {
		return web.Invalid("email", "a user with this email already exists")
	}
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	if err := st.AddEvent(r, store.Event{
		UserID:     user.ID,
		Actor:      user.Email,
		Action:     "user.invite",
		TargetType: "invite",
		TargetID:   inv.ID,
		TargetName: inv.Email,
	}); err != nil {
		slog.ErrorContext(r, "record event", "action", "user.invite", "error", err)
	}

	r.Session().Put(createdInviteSessionKey, "/invite?token="+url.QueryEscape(token))
	return web.Redirect("/settings?tab=users")
}

func DestroyInvite(r *web.Request) *web.Response {
	if !isOwner(r) {
		return web.Abort(http.StatusForbidden)
	}

	if _, err := services.Store(r).DeleteInvite(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings?tab=users")
}

func CreateOrg(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[OrgInput]()
	if err != nil {
		return web.Fail(err)
	}

	name := strings.TrimSpace(form.Name)
	if name == "" {
		return web.Invalid("name", orgNameMessage)
	}
	slug := strings.TrimSpace(form.Slug)
	if slug == "" {
		slug = slugFor(name)
	}
	if !slugPattern.MatchString(slug) {
		return web.Invalid("slug", "the slug must be 1 to 40 lower case letters, digits and hyphens")
	}

	user := models.CurrentUser(r)
	if _, err := services.Store(r).CreateOrganization(r, name, slug, user.ID); errors.Is(err, store.ErrConflict) {
		return web.Invalid("slug", "a team already uses this slug")
	} else if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings?tab=teams")
}

func DestroyPasskey(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := services.Store(r).DeletePasskey(r, user.ID, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings?tab=security")
}

func StoreNotificationChannel(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[ChannelInput]()
	if err != nil {
		return web.Fail(err)
	}

	name := strings.TrimSpace(form.Name)
	if name == "" {
		return web.Invalid("name", channelNameMessage)
	}
	field := "url"
	if form.Kind != "webhook" {
		field = "webhook_url"
	}
	cfg, err := notify.Merge(form.Kind, nil, map[string]string{field: form.URL})
	if errors.Is(err, notify.ErrInvalid) {
		return web.Invalid("url", strings.TrimPrefix(err.Error(), notify.ErrInvalid.Error()+": "))
	}
	if err != nil {
		return web.Fail(err)
	}
	if _, err := services.Store(r).CreateNotificationChannel(r, name, form.Kind, cfg); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a channel with this name already exists")
	} else if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings?tab=notifications")
}

func DestroyNotificationChannel(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	if err := services.Store(r).DeleteNotificationChannel(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings?tab=notifications")
}
