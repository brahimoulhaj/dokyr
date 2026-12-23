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
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/account"
	"app/internal/notify"
	"app/internal/proxy"
	"app/internal/store"
	"app/models"
	"app/services"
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
	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	if tab == "" {
		tab = "general"
	}
	if tab == "users" && !isOwner(r) {
		tab = "general"
	}

	return inertia.Render("Settings", inertia.Props{"tab": tab})
}

func UpdateGeneral(r *web.Request) *web.Response {
	if !isAdmin(r) || services.From(r).MultiTenant && !models.CurrentUser(r).PlatformAdmin {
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
		if mailHost, err := st.MailHost(r); err != nil {
			return web.Fail(err)
		} else if mailHost != "" && domain == mailHost {
			return web.Invalid("panel_domain", "this hostname is the mail server's domain")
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
		services.QueueProxy(r)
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
	base := strings.TrimSpace(form.Slug)
	auto := base == ""
	if auto {
		base = str.Slug(str.ASCII(name))
		if base == "" {
			base = "team"
		}
	} else if !slugPattern.MatchString(base) {
		return web.Invalid("slug", "the slug must be 1 to 40 lower case letters, digits and hyphens")
	}
	st := services.Store(r)
	user := models.CurrentUser(r)
	// Let the unique index arbitrate simultaneous creations.
	for attempt := 1; attempt <= 100; attempt++ {
		suffix := ""
		if attempt > 1 {
			suffix = fmt.Sprintf("-%d", attempt)
		}
		slug := strings.TrimRight(base[:min(len(base), 40-len(suffix))], "-") + suffix
		org, err := st.CreateOrganization(r, name, slug, user.ID)
		if errors.Is(err, store.ErrConflict) {
			if !auto {
				return web.Invalid("slug", "a team already uses this slug")
			}
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		if r.URL.Path == "/settings/data/orgs" {
			return web.JSON(map[string]string{"id": org.ID, "name": org.Name, "slug": org.Slug}).WithStatus(http.StatusCreated)
		}
		return web.Redirect("/settings?tab=teams")
	}
	return web.Invalid("name", "Please choose a more distinctive team name.")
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
