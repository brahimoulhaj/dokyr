package apps

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/internal/mail"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

var mailLocalPart = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]{0,63}$`)
var smtpVariables = []string{"SMTP_HOST", "SMTP_PORT", "SMTP_SECURE", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM"}

func appMailProps(r *web.Request, st *store.Store, app store.App) (inertia.Props, error) {
	server, err := st.GetMailServer(r)
	if err != nil {
		return nil, err
	}
	data := inertia.Props{"ready": server.Enabled && server.Status == store.MailReady}
	if data["ready"] != true {
		return data, nil
	}
	domains, err := st.ListMailDomains(r)
	if err != nil {
		return nil, err
	}
	available := make([]inertia.Props, 0, len(domains))
	for _, domain := range domains {
		if !domain.ForwardOnly && !domain.Pending {
			available = append(available, inertia.Props{"id": domain.ID, "name": domain.Name})
		}
	}
	data["domains"] = available
	link, err := st.GetMailAppLink(r, app.ID)
	if errors.Is(err, store.ErrNotFound) {
		return data, nil
	}
	if err != nil {
		return nil, err
	}
	account, err := st.GetMailAccount(r, link.AccountID)
	if err != nil {
		return nil, err
	}
	data["account"] = inertia.Props{"address": account.Address, "domain_id": account.DomainID, "local_part": account.LocalPart}
	if name, _, ok := strings.Cut(app.Environment["SMTP_FROM"], " <"); ok {
		data["from_name"] = name
	}
	return data, nil
}

type appMailInput struct {
	DomainID  string `json:"domain_id"`
	LocalPart string `json:"local_part"`
	FromName  string `json:"from_name"`
}

func ConnectMail(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[appMailInput]()
	if err != nil {
		return web.Fail(err)
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	in.FromName = strings.TrimSpace(in.FromName)
	if !mailLocalPart.MatchString(in.LocalPart) {
		return web.Invalid("mail", "enter the part before @, such as noreply")
	}
	if len(in.FromName) > 100 || strings.ContainsAny(in.FromName, "<>\"\r\n") {
		return web.Invalid("mail", "enter a sender name without angle brackets or quotes")
	}

	st := services.Store(r)
	old, err := st.GetMailAppLink(r, app.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return web.Fail(err)
	}
	if old.AccountID != "" && teams.FromContext(r).Role == models.Maintainer {
		return web.Abort(http.StatusForbidden)
	}
	if err := st.InOrg(r, store.KindMailDomain, in.DomainID); errors.Is(err, store.ErrNotFound) {
		return web.Invalid("mail", "choose a mail domain in this team")
	} else if err != nil {
		return web.Fail(err)
	}
	domain, err := st.GetMailDomain(r, in.DomainID)
	if err != nil {
		return web.Fail(err)
	}
	if domain.Pending || domain.ForwardOnly {
		return web.Invalid("mail", "choose a verified domain that can send mail")
	}

	client, fail := appMailClient(r)
	if fail != nil {
		return fail
	}
	server, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	account, made, err := sendingAccount(r, st, client, app, domain, in.LocalPart)
	if err != nil {
		return web.Invalid("mail", err.Error())
	}

	clean := func() {
		if made {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r), 10*time.Second)
			defer cancel()
			if client.DeleteAccount(ctx, account.StalwartID) == nil {
				_ = st.DeleteMailAccount(ctx, account.ID)
			}
		}
	}
	passwordID, password, err := client.CreateAppPassword(r, account.StalwartID, "app "+app.Name)
	if err != nil {
		clean()
		return appMailError(r, err)
	}

	input := appInputFrom(app)
	input.Environment, input.EnvMeta = maps.Clone(app.Environment), maps.Clone(app.EnvMeta)
	from := account.Address
	if in.FromName != "" {
		from = in.FromName + " <" + account.Address + ">"
	}
	for key, value := range map[string]string{
		"SMTP_HOST": server.Hostname, "SMTP_PORT": "587", "SMTP_SECURE": "false",
		"SMTP_USER": account.Address, "SMTP_PASSWORD": password, "SMTP_FROM": from,
	} {
		input.Environment[key] = value
		delete(input.EnvMeta, key)
	}
	input.EnvMeta["SMTP_PASSWORD"] = store.EnvVarMeta{Scope: store.EnvScopeRuntime, Secret: true}
	next := store.MailAppLink{AppID: app.ID, AccountID: account.ID, AppPasswordID: passwordID}
	if err := st.SaveAppMail(r, app.ID, input, old.AppPasswordID, &next); err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r), 10*time.Second)
		defer cancel()
		_ = client.DeleteAppPassword(ctx, account.StalwartID, passwordID)
		clean()
		return appMailError(r, err)
	}
	if old.AccountID != "" {
		if previous, err := st.GetMailAccount(r, old.AccountID); err == nil {
			if err := client.DeleteAppPassword(r, previous.StalwartID, old.AppPasswordID); err != nil {
				slog.WarnContext(r, "revoke previous app mail password", "app_id", app.ID, "error", err)
			}
		}
	}
	notifyApp(r, "app.connect_mail", app, account.Address)
	return settingsRedirect(r, app)
}

func sendingAccount(r *web.Request, st *store.Store, client *mail.Client, app store.App, domain store.MailDomain, local string) (store.MailAccount, bool, error) {
	forwards, err := st.ListMailForwards(r, domain.ID)
	if err != nil {
		return store.MailAccount{}, false, err
	}
	if slices.ContainsFunc(forwards, func(f store.MailForward) bool { return f.LocalPart == local }) {
		return store.MailAccount{}, false, errors.New("this address forwards mail elsewhere")
	}
	accounts, err := st.ListMailAccounts(r, domain.ID)
	if err != nil {
		return store.MailAccount{}, false, err
	}
	for _, account := range accounts {
		if account.LocalPart == local {
			return account, false, nil
		}
		if slices.Contains(account.Aliases, local) {
			return store.MailAccount{}, false, errors.New("this address is an alias; choose its mailbox")
		}
	}
	id, err := client.CreateAccount(r, mail.NewAccount{Name: local, DomainID: domain.StalwartID, Description: app.Name, Password: auth.NewToken()})
	if err != nil {
		return store.MailAccount{}, false, err
	}
	account, err := st.CreateMailAccount(r, domain.ID, store.MailAccountInput{LocalPart: local, DisplayName: app.Name, Kind: store.MailApp, AppID: app.ID}, id)
	if err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r), 10*time.Second)
		defer cancel()
		_ = client.DeleteAccount(ctx, id)
	}
	return account, err == nil, err
}

func DisconnectMail(r *web.Request) *web.Response {
	app, fail := loadApp(r)
	if fail != nil {
		return fail
	}
	st := services.Store(r)
	link, err := st.GetMailAppLink(r, app.ID)
	if errors.Is(err, store.ErrNotFound) {
		return settingsRedirect(r, app)
	}
	if err != nil {
		return web.Fail(err)
	}
	account, err := st.GetMailAccount(r, link.AccountID)
	if err != nil {
		return web.Fail(err)
	}
	client, fail := appMailClient(r)
	if fail != nil {
		return fail
	}
	if err := client.DeleteAppPassword(r, account.StalwartID, link.AppPasswordID); err != nil {
		return appMailError(r, err)
	}

	input := appInputFrom(app)
	input.Environment, input.EnvMeta = maps.Clone(app.Environment), maps.Clone(app.EnvMeta)
	for _, key := range smtpVariables {
		delete(input.Environment, key)
		delete(input.EnvMeta, key)
	}
	if err := st.SaveAppMail(r, app.ID, input, link.AppPasswordID, nil); err != nil {
		return appMailError(r, err)
	}
	if account.Kind == store.MailApp && account.AppID == app.ID {
		if others, err := st.MailAppLinks(r, account.ID); err == nil && len(others) == 0 && client.DeleteAccount(r, account.StalwartID) == nil {
			_ = st.DeleteMailAccount(r, account.ID)
		}
	}
	notifyApp(r, "app.disconnect_mail", app, account.Address)
	return settingsRedirect(r, app)
}

func appMailClient(r *web.Request) (*mail.Client, *web.Response) {
	server := services.From(r).Mail
	if server == nil {
		return nil, web.Invalid("mail", "the mail server is unavailable")
	}
	client, err := server.Client(r)
	if err != nil {
		return nil, appMailError(r, err)
	}
	return client, nil
}

func appMailError(r *web.Request, err error) *web.Response {
	slog.WarnContext(r, "app mail settings", "error", err)
	return web.Invalid("mail", "could not update the app's mail connection")
}
