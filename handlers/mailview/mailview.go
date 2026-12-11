package mailview

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type Query struct {
	Tab    string `json:"tab"`
	Domain string `json:"domain"`
}

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	server, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	domains, err := st.ListMailDomains(r)
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "domains"
	if q.Tab == "server" {
		tab = "server"
	}

	return inertia.Render("Mail", inertia.Props{
		"tab":     tab,
		"server":  server,
		"domains": domains,
	})
}

type ServerInput struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"`
}

func UpdateServer(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || team.Role != models.Owner {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[ServerInput]()
	if err != nil {
		return web.Fail(err)
	}

	hostname := strings.ToLower(strings.TrimSpace(in.Hostname))
	if in.Enabled && hostname == "" {
		return web.Invalid("hostname", "mail server hostname is required")
	}

	if svc := services.From(r); svc != nil && svc.Mail != nil {
		if in.Enabled {
			if _, err := svc.Mail.Install(r, hostname); err != nil {
				return web.Redirect("/mail?tab=server").With("status", "mail-error: "+err.Error())
			}
		} else {
			if err := svc.Mail.Disable(r); err != nil {
				return web.Redirect("/mail?tab=server").With("status", "mail-error: "+err.Error())
			}
		}
	} else {
		st := services.Store(r)
		cur, err := st.GetMailServer(r)
		if err != nil {
			return web.Fail(err)
		}
		cur.Enabled = in.Enabled
		cur.Hostname = hostname
		if in.Enabled {
			cur.Status = store.MailReady
		} else {
			cur.Status = ""
		}
		if err := st.SetMailServer(r, cur); err != nil {
			return web.Fail(err)
		}
	}

	dispatchMailChanged(r)
	return web.Redirect("/mail?tab=server").With("status", "mail-updated")
}

type DomainInput struct {
	Name        string `json:"name"`
	ForwardOnly bool   `json:"forward_only"`
}

func StoreDomain(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[DomainInput]()
	if err != nil {
		return web.Fail(err)
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" {
		return web.Invalid("name", "domain name is required")
	}

	if _, err := services.Store(r).CreateMailDomain(r, name, "", in.ForwardOnly); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "this mail domain already exists")
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchMailChanged(r)
	return web.Redirect("/mail?tab=domains")
}

func DestroyDomain(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	if err := services.Store(r).DeleteMailDomain(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchMailChanged(r)
	return web.Redirect("/mail?tab=domains")
}

func Operation(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	var op any
	if svc := services.From(r); svc != nil && svc.Mail != nil {
		if current, ok := svc.Mail.Operation(); ok {
			op = current
		}
	}

	return web.JSON(map[string]any{
		"operation": op,
	}).WithHeader("Cache-Control", "no-store")
}

func OperationLog(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	var b strings.Builder
	if svc := services.From(r); svc != nil && svc.Mail != nil {
		for _, line := range svc.Mail.OperationLog() {
			b.WriteString(line.Text)
			b.WriteByte('\n')
		}
	}

	return web.Text(b.String()).WithHeader("Cache-Control", "no-store")
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

func dispatchMailChanged(r *web.Request) {
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "mail",
		})
	}
}
