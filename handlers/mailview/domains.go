package mailview

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/mail"
	"app/internal/store"
	"app/models"
	"app/services"
)

var domainViews = []string{"mailboxes", "forwards", "dns", "settings"}

// DomainsProps are the props of the Domains tab: the organisation's domains, which one is
// open and on which of its views (from ?domain= and ?view=).
func DomainsProps(r *web.Request) (inertia.Props, *web.Response) {
	st := services.Store(r)
	cfg, err := st.GetMailServer(r)
	if err != nil {
		return nil, web.Fail(err)
	}
	domains, err := st.ListMailDomains(r)
	if err != nil {
		return nil, web.Fail(err)
	}

	query := r.URL.Query()
	selected := ""
	view := ""
	if len(domains) > 0 {
		open := domains[0]
		if i := slices.IndexFunc(domains, func(d store.MailDomain) bool { return d.ID == query.Get("domain") }); i >= 0 {
			open = domains[i]
		}
		selected = open.ID
		view = domainView(open, query.Get("view"))
	}

	return inertia.Props{
		"domains":         domains,
		"selected_domain": selected,
		"domain_view":     view,
		"mail_ready":      cfg.Enabled && cfg.AdminUser != "",
	}, nil
}

func domainView(d store.MailDomain, wanted string) string {
	switch {
	case d.Pending:
		return "dns"
	case d.ForwardOnly && wanted == "mailboxes":
		return "forwards"
	case slices.Contains(domainViews, wanted):
		return wanted
	case d.ForwardOnly:
		return "forwards"
	}
	return "mailboxes"
}

type recordStatus struct {
	mail.Record
	Status string   `json:"status,omitempty"`
	Found  []string `json:"found,omitempty"`
}

type domainDetail struct {
	store.MailDomain
	Records []recordStatus `json:"records"`
}

// Show answers a domain with the DNS records it needs; with ?check=1 each is looked up.
func Show(r *web.Request) *web.Response {
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	check := r.URL.Query().Get("check") == "1"

	if d.Pending {
		cfg, err := services.Store(r).GetMailServer(r)
		if err != nil {
			return web.Fail(err)
		}
		out := domainDetail{MailDomain: d}
		for _, rec := range proofRecords(d, cfg.Hostname) {
			item := recordStatus{Record: rec}
			if check {
				item.Status, item.Found = checkRecord(r, rec)
			}
			out.Records = append(out.Records, item)
		}
		return noStore(web.JSON(out))
	}

	sd, err := cl.Domain(r, d.StalwartID)
	if err != nil {
		return mailFailure(err)
	}
	out := domainDetail{MailDomain: d, Records: []recordStatus{}}
	for _, rec := range mail.ParseZone(sd.ZoneFile) {
		if !mail.Served(rec) {
			continue
		}
		item := recordStatus{Record: rec}
		if check {
			item.Status, item.Found = checkRecord(r, rec)
		}
		out.Records = append(out.Records, item)
	}
	return noStore(web.JSON(out))
}

type DomainSettingsInput struct {
	ForwardOnly *bool   `json:"forward_only"`
	CatchAll    *string `json:"catch_all"`
}

// Update sets whether a domain only forwards, and its catch-all.
func Update(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[DomainSettingsInput]()
	if err != nil {
		return web.Fail(err)
	}
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	if fail := pendingDomain(d); fail != nil {
		return fail
	}

	forwardOnly, catchAll := d.ForwardOnly, d.CatchAll
	if in.ForwardOnly != nil {
		forwardOnly = *in.ForwardOnly
		if forwardOnly && d.Accounts > 0 {
			return web.Abortf(http.StatusConflict, "delete the domain's mailboxes first")
		}
	}
	if in.CatchAll != nil {
		catchAll = ""
		if strings.TrimSpace(*in.CatchAll) != "" {
			catchAll = fullAddress(*in.CatchAll)
			if catchAll == "" {
				return web.Invalid("catch_all", "catch_all must be a full address like you@gmail.com, or empty")
			}
			if local, onDomain := strings.CutSuffix(catchAll, "@"+d.Name); onDomain {
				taken, err := domainAddresses(r, d.ID)
				if err != nil {
					return web.Fail(err)
				}
				if !slices.ContainsFunc(taken, func(a store.MailAccount) bool { return a.LocalPart == local || slices.Contains(a.Aliases, local) }) {
					return web.Invalid("catch_all", "catch_all on the domain itself must be one of its addresses")
				}
			}
		}
	}

	if catchAll != d.CatchAll {
		cl, fail := readyMailClient(r)
		if fail != nil {
			return fail
		}
		if err := cl.SetCatchAll(r, d.StalwartID, catchAll); err != nil {
			return mailFailure(err)
		}
	}
	d, err = services.Store(r).UpdateMailDomain(r, d.ID, forwardOnly, catchAll)
	if err != nil {
		return web.Fail(err)
	}

	applyMail(r)
	dispatchMailChanged(r)
	return web.JSON(d)
}

// Verify proves a pending domain: once its MX record points at the mail server, the
// domain goes on the server and its other records follow.
func Verify(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	if !d.Pending {
		return web.JSON(d)
	}
	st := services.Store(r)
	cfg, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}

	for _, rec := range proofRecords(d, cfg.Hostname) {
		if status, _ := checkRecord(r, rec); status != "ok" {
			return web.Invalid("domain", "the required MX and verification TXT records were not found")
		}
	}
	sid, made, err := serverDomain(r, cl, d.Name)
	if err != nil {
		return mailFailure(err)
	}
	d, err = st.VerifyMailDomain(r, d.ID, sid)
	if err != nil {
		if made {
			_ = cl.DeleteDomain(context.WithoutCancel(r), sid)
		}
		return web.Fail(err)
	}

	applyMail(r)
	dispatchMailChanged(r)
	return web.JSON(d)
}

func proofRecords(d store.MailDomain, host string) []mail.Record {
	return []mail.Record{
		{Name: d.Name, Type: "MX", Value: host, Priority: 10, Purpose: "mx", Required: true},
		{Name: d.Name, Type: "TXT", Value: "dokyr-mail-verification=" + d.ID, Purpose: "verification", Required: true},
	}
}

// serverDomain puts the domain on the mail server. A domain left there by an earlier
// attempt is taken over: the panel's records say who owns a domain, and nobody does.
func serverDomain(ctx context.Context, cl *mail.Client, name string) (sid string, made bool, err error) {
	sid, err = cl.FindDomain(ctx, name)
	if err == nil && sid == "" {
		sid, err = cl.CreateDomain(ctx, name)
		made = err == nil
	}
	return sid, made, err
}

func loadDomain(r *web.Request) (store.MailDomain, *web.Response) {
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindMailDomain, id); err != nil {
		return store.MailDomain{}, notFound(err)
	}
	d, err := st.GetMailDomain(r, id)
	if err != nil {
		return store.MailDomain{}, notFound(err)
	}
	return d, nil
}

func notFound(err error) *web.Response {
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	return web.Fail(err)
}

func pendingDomain(d store.MailDomain) *web.Response {
	if d.Pending {
		return web.Abortf(http.StatusConflict, "verify this domain first: point its MX record at the mail server")
	}
	return nil
}

func noStore(res *web.Response) *web.Response {
	return res.WithHeader("Cache-Control", "no-store")
}

// mailClient is the admin client of a ready mail server; it answers 409 otherwise.
func readyMailClient(r *web.Request) (*mail.Client, *web.Response) {
	svc := services.From(r)
	if svc == nil || svc.Mail == nil {
		return nil, web.Abortf(http.StatusServiceUnavailable, "the mail server is not available")
	}
	cl, err := svc.Mail.Client(r)
	if errors.Is(err, mail.ErrNotReady) {
		return nil, web.Abortf(http.StatusConflict, "the mail server is not installed or not ready yet")
	}
	if err != nil {
		return nil, web.Fail(err)
	}
	return cl, nil
}

func mailFailure(err error) *web.Response {
	var serverErr *mail.Error
	switch {
	case errors.As(err, &serverErr):
		return web.Abortf(http.StatusBadGateway, "%s", err.Error())
	case errors.Is(err, mail.ErrUnauthorized):
		return web.Fail(err)
	}
	return web.Abortf(http.StatusBadGateway, "the mail server does not answer")
}

// applyMail sets the mail server up in the background, so the forwards' sender script follows.
func applyMail(r *web.Request) {
	svc := services.From(r)
	if svc == nil || svc.Mail == nil {
		return
	}
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "mail.apply", Label: "Update mail server", Href: "/mail"}); err != nil {
		slog.Error("queue mail configuration", "error", err)
	}
}

func checkRecord(ctx context.Context, rec mail.Record) (string, []string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return lookupRecord(ctx, net.DefaultResolver, rec)
}

// lookupRecord checks one record against DNS: ok, missing, or different with what DNS
// answers instead.
func lookupRecord(ctx context.Context, res *net.Resolver, rec mail.Record) (string, []string) {
	var found []string
	var err error
	match := false
	same := func(a, b string) bool {
		return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
	}

	switch rec.Type {
	case "MX":
		var mxs []*net.MX
		mxs, err = res.LookupMX(ctx, rec.Name)
		for _, mx := range mxs {
			found = append(found, strings.TrimSuffix(mx.Host, "."))
			match = match || same(mx.Host, rec.Value)
		}
	case "TXT":
		var txts []string
		txts, err = res.LookupTXT(ctx, rec.Name)
		squash := strings.NewReplacer(" ", "", "\t", "")
		for _, t := range txts {
			if rec.Purpose == "verification" {
				if t == rec.Value {
					match = true
					found = append(found, t)
				}
				continue
			}
			// Only the records of the same kind: a name has other TXT records too...
			if kind, _, _ := strings.Cut(rec.Value, ";"); !strings.HasPrefix(t, strings.Fields(kind)[0]) {
				continue
			}
			found = append(found, t)
			match = match || squash.Replace(t) == squash.Replace(rec.Value) || (rec.Purpose == "spf" && mail.SPFCovers(t, rec.Value))
		}
	case "CNAME":
		var cname string
		cname, err = res.LookupCNAME(ctx, rec.Name)
		if err == nil && !same(cname, rec.Name) {
			found = append(found, strings.TrimSuffix(cname, "."))
			match = same(cname, rec.Value)
		}
	case "SRV":
		var srvs []*net.SRV
		_, srvs, err = res.LookupSRV(ctx, "", "", rec.Name)
		fields := strings.Fields(rec.Value)
		for _, srv := range srvs {
			found = append(found, strings.TrimSuffix(srv.Target, ".")+":"+strconv.Itoa(int(srv.Port)))
			match = match || (len(fields) == 4 && same(srv.Target, fields[3]) && strconv.Itoa(int(srv.Port)) == fields[2])
		}
	default:
		return "", nil
	}

	switch {
	case match:
		return "ok", nil
	case len(found) == 0 || err != nil:
		return "missing", nil
	}
	return "different", found
}
