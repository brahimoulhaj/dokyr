package mailview

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/internal/mail"
	"app/internal/notify"
	"app/internal/store"
	"app/services"
)

// maxMailQuotaMB is 1 TiB.
const maxMailQuotaMB = 1 << 20

type accountJSON struct {
	store.MailAccount
	UsedMB   *int64 `json:"used_mb,omitempty"`
	Password string `json:"password,omitempty"`
}

type AccountInput struct {
	LocalPart   string   `json:"local_part"`
	DisplayName string   `json:"display_name"`
	Password    string   `json:"password"`
	QuotaMB     int      `json:"quota_mb"`
	Aliases     []string `json:"aliases"`
}

func IndexAccounts(r *web.Request) *web.Response {
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	list, err := services.Store(r).ListMailAccounts(r, d.ID)
	if err != nil {
		return web.Fail(err)
	}

	out := make([]accountJSON, len(list))
	ids := make([]string, len(list))
	for i, a := range list {
		out[i] = accountJSON{MailAccount: a}
		ids[i] = a.StalwartID
	}
	// Disk use is the server's: shown when it answers...
	if cl, fail := readyMailClient(r); fail == nil {
		if use, err := cl.Usage(r, ids); err == nil {
			for i := range out {
				if b, ok := use[out[i].StalwartID]; ok {
					mb := b >> 20
					out[i].UsedMB = &mb
				}
			}
		}
	}
	return noStore(web.JSON(out))
}

// StoreAccount makes a mailbox. Without a password the panel makes one and answers it once.
func StoreAccount(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[AccountInput]()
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
	if d.ForwardOnly {
		return web.Abortf(http.StatusConflict, "this domain only forwards mail: it has no mailboxes")
	}

	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if !mailLocalPart.MatchString(in.LocalPart) {
		return web.Invalid("local_part", "local_part must be the part before the @, like anna")
	}
	others, err := domainAddresses(r, d.ID)
	if err != nil {
		return web.Fail(err)
	}
	if fail := checkAccount(&in, others); fail != nil {
		return fail
	}
	made := ""
	if in.Password == "" {
		if made, err = newMailPassword(); err != nil {
			return web.Fail(err)
		}
		in.Password = made
	} else if fail := checkMailPassword(in.Password); fail != nil {
		return fail
	}

	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	sid, err := cl.CreateAccount(r, mail.NewAccount{
		Name: in.LocalPart, DomainID: d.StalwartID, Description: in.DisplayName, Password: in.Password,
		QuotaBytes: int64(in.QuotaMB) << 20, Aliases: aliasesOn(d.StalwartID, in.Aliases),
	})
	if err != nil {
		return mailFailure(err)
	}
	a, err := services.Store(r).CreateMailAccount(r, d.ID, store.MailAccountInput{
		LocalPart: in.LocalPart, DisplayName: in.DisplayName, QuotaMB: in.QuotaMB, Aliases: in.Aliases,
	}, sid)
	if errors.Is(err, store.ErrConflict) {
		_ = cl.DeleteAccount(context.WithoutCancel(r), sid)
		return web.Invalid("local_part", "this address is already used on the domain")
	} else if err != nil {
		_ = cl.DeleteAccount(context.WithoutCancel(r), sid)
		return web.Fail(err)
	}

	dispatchMailChanged(r)
	return web.Created(accountJSON{MailAccount: a, Password: made})
}

func UpdateAccount(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[AccountInput]()
	if err != nil {
		return web.Fail(err)
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	if in.Password != "" || (in.LocalPart != "" && in.LocalPart != a.LocalPart) {
		return web.Invalid("local_part", "the address cannot change; set the password with PUT /password")
	}
	in.LocalPart = a.LocalPart

	all, err := domainAddresses(r, a.DomainID)
	if err != nil {
		return web.Fail(err)
	}
	others := slices.DeleteFunc(all, func(o store.MailAccount) bool { return o.ID == a.ID })
	if fail := checkAccount(&in, others); fail != nil {
		return fail
	}
	st := services.Store(r)
	d, err := st.GetMailDomain(r, a.DomainID)
	if err != nil {
		return notFound(err)
	}

	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if in.DisplayName != a.DisplayName {
		err = cl.SetDescription(r, a.StalwartID, in.DisplayName)
	}
	if err == nil && in.QuotaMB != a.QuotaMB {
		err = cl.SetQuota(r, a.StalwartID, int64(in.QuotaMB)<<20)
	}
	if err == nil && strings.Join(in.Aliases, ",") != strings.Join(a.Aliases, ",") {
		err = cl.SetAliases(r, a.StalwartID, aliasesOn(d.StalwartID, in.Aliases))
	}
	if err != nil {
		return mailFailure(err)
	}
	a, err = st.UpdateMailAccount(r, a.ID, store.MailAccountInput{DisplayName: in.DisplayName, QuotaMB: in.QuotaMB, Aliases: in.Aliases})
	if err != nil {
		return notFound(err)
	}

	dispatchMailChanged(r)
	return web.JSON(accountJSON{MailAccount: a})
}

type PasswordInput struct {
	Password string `json:"password"`
}

// UpdatePassword replaces the mailbox's password; without one the panel makes one and
// answers it once.
func UpdatePassword(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[PasswordInput]()
	if err != nil {
		return web.Fail(err)
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	made := ""
	if in.Password == "" {
		if made, err = newMailPassword(); err != nil {
			return web.Fail(err)
		}
		in.Password = made
	} else if fail := checkMailPassword(in.Password); fail != nil {
		return fail
	}

	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if err := cl.SetPassword(r, a.StalwartID, in.Password); err != nil {
		return mailFailure(err)
	}
	return noStore(web.JSON(accountJSON{MailAccount: a, Password: made}))
}

func DestroyAccount(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if err := cl.DeleteAccount(r, a.StalwartID); err != nil {
		return mailFailure(err)
	}
	if err := services.Store(r).DeleteMailAccount(r, a.ID); err != nil {
		return notFound(err)
	}

	dispatchMailChanged(r)
	return web.NoContent()
}

type appPasswordJSON struct {
	mail.AppPassword
	Secret string `json:"secret,omitempty"`
}

func IndexAppPasswords(r *web.Request) *web.Response {
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	list, err := cl.AppPasswords(r, a.StalwartID)
	if err != nil {
		return mailFailure(err)
	}
	if list == nil {
		list = []mail.AppPassword{}
	}
	return noStore(web.JSON(list))
}

type AppPasswordInput struct {
	Description string `json:"description"`
}

func StoreAppPassword(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[AppPasswordInput]()
	if err != nil {
		return web.Fail(err)
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" || len(in.Description) > 64 {
		return web.Invalid("description", "name the device or app, in at most 64 characters")
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	id, secret, err := cl.CreateAppPassword(r, a.StalwartID, in.Description)
	if err != nil {
		return mailFailure(err)
	}
	return noStore(web.Created(appPasswordJSON{AppPassword: mail.AppPassword{ID: id, Description: in.Description}, Secret: secret}))
}

func DestroyAppPassword(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}
	if err := cl.DeleteAppPassword(r, a.StalwartID, r.PathValue("password")); err != nil {
		return mailFailure(err)
	}
	return web.NoContent()
}

type ChannelInput struct {
	Name string `json:"name"`
	To   string `json:"to"`
}

// StoreChannel makes an email notification channel that sends as the mailbox, through the
// mail server, with an app password of its own.
func StoreChannel(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[ChannelInput]()
	if err != nil {
		return web.Fail(err)
	}
	a, fail := loadAccount(r)
	if fail != nil {
		return fail
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "Email from " + a.Address
	}
	if len(in.Name) > 64 {
		return web.Invalid("name", "enter a name of at most 64 characters")
	}
	st := services.Store(r)
	mcfg, err := st.GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}

	cfg := map[string]string{"host": mcfg.Hostname, "port": "587", "security": "starttls", "username": a.Address, "from": a.Address, "to": in.To}
	if _, err := notify.Merge("email", nil, cfg); err != nil {
		return channelError("to", err)
	}
	pwID, secret, err := cl.CreateAppPassword(r, a.StalwartID, "panel alerts")
	if err != nil {
		return mailFailure(err)
	}
	cfg["password"] = secret
	cfg, err = notify.Merge("email", nil, cfg)
	if err == nil {
		var c store.NotificationChannel
		if c, err = st.CreateNotificationChannel(r, in.Name, "email", cfg); err == nil {
			return web.Created(c)
		}
	}
	_ = cl.DeleteAppPassword(context.WithoutCancel(r), a.StalwartID, pwID)
	return channelError("name", err)
}

func channelError(field string, err error) *web.Response {
	if errors.Is(err, notify.ErrInvalid) {
		return web.Invalid(field, strings.TrimPrefix(err.Error(), notify.ErrInvalid.Error()+": "))
	}
	if errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "a channel with this name already exists")
	}
	return web.Fail(err)
}

type SMTPInput struct {
	LocalPart   string `json:"local_part"`
	Description string `json:"description"`
}

type smtpCredentials struct {
	Account  store.MailAccount `json:"account"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	PortTLS  int               `json:"port_tls"`
	Username string            `json:"username"`
	Password string            `json:"password"`
	From     string            `json:"from"`
}

// StoreSMTP gives an app that runs somewhere else what it needs to send mail from the
// domain: the mailbox local_part (made as a sending account when it does not exist) and a
// new app password named after the app.
func StoreSMTP(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	in, err := r.Bind[SMTPInput]()
	if err != nil {
		return web.Fail(err)
	}
	in.LocalPart = strings.ToLower(strings.TrimSpace(in.LocalPart))
	if in.LocalPart == "" {
		in.LocalPart = "noreply"
	}
	in.Description = strings.TrimSpace(in.Description)
	if !mailLocalPart.MatchString(in.LocalPart) {
		return web.Invalid("local_part", "local_part must be the part before the @, like anna")
	}
	if in.Description == "" || len(in.Description) > 64 {
		return web.Invalid("description", "name the device or app, in at most 64 characters")
	}
	d, fail := loadDomain(r)
	if fail != nil {
		return fail
	}
	cfg, err := services.Store(r).GetMailServer(r)
	if err != nil {
		return web.Fail(err)
	}
	cl, fail := readyMailClient(r)
	if fail != nil {
		return fail
	}

	acc, made, fail := sendingAccount(r, cl, d, in.LocalPart, in.Description)
	if fail != nil {
		return fail
	}
	_, secret, err := cl.CreateAppPassword(r, acc.StalwartID, in.Description)
	if err != nil {
		if made {
			_ = cl.DeleteAccount(context.WithoutCancel(r), acc.StalwartID)
			_ = services.Store(r).DeleteMailAccount(context.WithoutCancel(r), acc.ID)
		}
		return mailFailure(err)
	}

	dispatchMailChanged(r)
	return noStore(web.Created(smtpCredentials{
		Account: acc, Host: cfg.Hostname, Port: 587, PortTLS: 465,
		Username: acc.Address, Password: secret, From: acc.Address,
	}))
}

// sendingAccount is the mailbox local_part on the domain that an app sends as: an
// existing one of that address, or a new sending account (made says so).
func sendingAccount(r *web.Request, cl *mail.Client, d store.MailDomain, localPart, name string) (acc store.MailAccount, made bool, fail *web.Response) {
	if fail := pendingDomain(d); fail != nil {
		return acc, false, fail
	}
	if d.ForwardOnly {
		return acc, false, web.Abortf(http.StatusConflict, "this domain only forwards mail: it has no mailboxes")
	}
	st := services.Store(r)
	forwards, err := st.ListMailForwards(r, d.ID)
	if err != nil {
		return acc, false, web.Fail(err)
	}
	if slices.ContainsFunc(forwards, func(f store.MailForward) bool { return f.LocalPart == localPart }) {
		return acc, false, web.Invalid("local_part", "this address forwards mail elsewhere: pick another one")
	}
	accounts, err := st.ListMailAccounts(r, d.ID)
	if err != nil {
		return acc, false, web.Fail(err)
	}
	for _, a := range accounts {
		if a.LocalPart == localPart {
			acc = a
		} else if slices.Contains(a.Aliases, localPart) {
			return acc, false, web.Invalid("local_part", "this address is an alias of "+a.Address+": send as that mailbox")
		}
	}
	if acc.ID != "" {
		return acc, false, nil
	}

	secret, err := newMailPassword()
	if err != nil {
		return acc, false, web.Fail(err)
	}
	sid, err := cl.CreateAccount(r, mail.NewAccount{Name: localPart, DomainID: d.StalwartID, Description: name, Password: secret})
	if err != nil {
		return acc, false, mailFailure(err)
	}
	acc, err = st.CreateMailAccount(r, d.ID, store.MailAccountInput{LocalPart: localPart, DisplayName: name, Kind: store.MailApp}, sid)
	if errors.Is(err, store.ErrConflict) {
		_ = cl.DeleteAccount(context.WithoutCancel(r), sid)
		return acc, false, web.Invalid("local_part", "this address is already used on the domain")
	} else if err != nil {
		_ = cl.DeleteAccount(context.WithoutCancel(r), sid)
		return acc, false, web.Fail(err)
	}
	return acc, true, nil
}

func loadAccount(r *web.Request) (store.MailAccount, *web.Response) {
	st := services.Store(r)
	id := r.PathValue("id")
	if err := st.InOrg(r, store.KindMailAccount, id); err != nil {
		return store.MailAccount{}, notFound(err)
	}
	a, err := st.GetMailAccount(r, id)
	if err != nil {
		return store.MailAccount{}, notFound(err)
	}
	return a, nil
}

// checkAccount checks a mailbox's fields; others are the domain's other addresses, which
// it cannot take.
func checkAccount(in *AccountInput, others []store.MailAccount) *web.Response {
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if len(in.DisplayName) > 100 {
		return web.Invalid("display_name", "display_name must be at most 100 characters")
	}
	if in.QuotaMB < 0 || in.QuotaMB > maxMailQuotaMB {
		return web.Invalid("quota_mb", "quota_mb must be between 0 (no limit) and 1048576")
	}
	if len(in.Aliases) > 20 {
		return web.Invalid("aliases", "a mailbox has at most 20 aliases")
	}

	taken := map[string]bool{}
	for _, o := range others {
		taken[o.LocalPart] = true
		for _, alias := range o.Aliases {
			taken[alias] = true
		}
	}
	if taken[in.LocalPart] {
		return web.Invalid("local_part", "this address is already used on the domain")
	}

	seen := map[string]bool{in.LocalPart: true}
	clean := []string{}
	for _, alias := range in.Aliases {
		alias = strings.ToLower(strings.TrimSpace(alias))
		switch {
		case !mailLocalPart.MatchString(alias):
			return web.Invalid("aliases", "each alias must be the part before the @, like contact")
		case seen[alias]:
			continue
		case taken[alias]:
			return web.Invalid("aliases", "alias "+alias+" is already used on the domain")
		}
		seen[alias] = true
		clean = append(clean, alias)
	}
	in.Aliases = clean
	return nil
}

func checkMailPassword(p string) *web.Response {
	if len(p) < 12 || len(p) > 200 {
		return web.Invalid("password", "password must be at least 12 characters")
	}
	return nil
}

// newMailPassword is 20 characters easy to type on a phone.
func newMailPassword() (string, error) {
	const chars = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 20)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return "", err
		}
		b[i] = chars[n.Int64()]
	}
	return string(b), nil
}

func aliasesOn(domainID string, names []string) []mail.Alias {
	out := make([]mail.Alias, len(names))
	for i, n := range names {
		out[i] = mail.Alias{Name: n, DomainID: domainID}
	}
	return out
}
