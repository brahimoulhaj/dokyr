package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"app/internal/id"
)

const settingMailServer = "mail_server"

// Mail server states.
const (
	MailOff        = ""           // never installed, or removed
	MailInstalling = "installing" // container started, first setup not done
	MailReady      = "ready"
	MailFailed     = "failed" // see LastError; the next Apply tries again
)

// MailServerSettings are the panel's mail server (Stalwart). The secrets are sealed at rest.
type MailServerSettings struct {
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status"`
	Hostname  string `json:"hostname"` // mail.<panel domain>: the MX of every domain
	LastError string `json:"last_error,omitempty"`
	// AdminUser is the admin the first setup made; the panel manages the server as it.
	AdminUser   string `json:"admin_user,omitempty"`
	AdminSecret string `json:"-"`
	// RecoverySecret logs in while the server is in bootstrap mode, before AdminUser exists.
	RecoverySecret string `json:"-"`
	// What the panel has set on the server, so it does each once.
	CertificateID string `json:"certificate_id,omitempty"`
	CertificateAt string `json:"certificate_at,omitempty"` // hash of the PEM pushed last
	Submission    bool   `json:"submission,omitempty"`     // the 587 listener was added
	// Webmail runs Roundcube on the mail hostname, at /webmail; WebmailKey encrypts the
	// passwords it keeps in its sessions.
	Webmail    bool   `json:"webmail,omitempty"`
	WebmailKey string `json:"-"`
	// Relay sends outside mail through another provider's SMTP server instead of
	// straight to each recipient's MX; RelayAt is a hash of what was set on the server.
	Relay   MailRelay `json:"relay"`
	RelayAt string    `json:"relay_at,omitempty"`
	// HourlyLimit caps the messages the mailboxes and apps of each domain may send in an
	// hour (0: no cap). Mail coming in from outside is not counted.
	HourlyLimit int `json:"hourly_limit,omitempty"`
}

// MailRelay is an outside SMTP server the mail server hands outgoing mail to (Amazon
// SES, Brevo, Mailgun…). An empty Host means none: mail goes to each recipient's MX.
type MailRelay struct {
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	TLS      bool   `json:"tls,omitempty"` // TLS from the start (465); else STARTTLS
	Username string `json:"username,omitempty"`
	Password string `json:"-"`
}

type storedMailServer struct {
	MailServerSettings
	SealedAdmin    string `json:"admin_secret,omitempty"`
	SealedRecovery string `json:"recovery_secret,omitempty"`
	SealedWebmail  string `json:"webmail_key,omitempty"`
	SealedRelay    string `json:"relay_password,omitempty"`
}

func (s *Store) unseal(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if s.box == nil {
		return "", errors.New("mail server: no encryption key loaded")
	}
	plain, err := s.box.Decrypt(v)
	return string(plain), err
}

func (s *Store) seal(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if s.box == nil {
		return "", errors.New("mail server: no encryption key loaded")
	}
	return s.box.Encrypt([]byte(v))
}

// MailHost returns the hostname the mail server owns, "" without one. It stays reserved
// while the server is turned off: it cannot change after the install.
func (s *Store) MailHost(ctx context.Context) (string, error) {
	ms, err := s.GetMailServer(ctx)
	if err != nil || (!ms.Enabled && ms.AdminUser == "") {
		return "", err
	}
	return ms.Hostname, nil
}

// GetMailServer returns the saved settings; the zero value (off) when never saved.
func (s *Store) GetMailServer(ctx context.Context) (MailServerSettings, error) {
	raw, ok, err := s.GetSetting(ctx, settingMailServer)
	if err != nil || !ok {
		return MailServerSettings{}, err
	}
	var st storedMailServer
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return MailServerSettings{}, err
	}
	out := st.MailServerSettings
	if out.AdminSecret, err = s.unseal(st.SealedAdmin); err != nil {
		return out, err
	}
	if out.RecoverySecret, err = s.unseal(st.SealedRecovery); err != nil {
		return out, err
	}
	if out.WebmailKey, err = s.unseal(st.SealedWebmail); err != nil {
		return out, err
	}
	if out.Relay.Password, err = s.unseal(st.SealedRelay); err != nil {
		return out, err
	}
	return out, nil
}

func (s *Store) SetMailServer(ctx context.Context, in MailServerSettings) error {
	st := storedMailServer{MailServerSettings: in}
	var err error
	if st.SealedAdmin, err = s.seal(in.AdminSecret); err != nil {
		return err
	}
	if st.SealedRecovery, err = s.seal(in.RecoverySecret); err != nil {
		return err
	}
	if st.SealedWebmail, err = s.seal(in.WebmailKey); err != nil {
		return err
	}
	if st.SealedRelay, err = s.seal(in.Relay.Password); err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.SetSetting(ctx, settingMailServer, string(raw))
}

// MailDomain is a domain an organisation receives and sends mail for.
type MailDomain struct {
	ID         string `json:"id"`
	OrgID      string `json:"org_id"`
	Name       string `json:"name"`
	StalwartID string `json:"-"`
	VerifiedAt string `json:"verified_at,omitempty"`
	// Pending: added by a team that has yet to prove it owns the domain (its MX record
	// pointing at the mail server). Not on the mail server until then.
	Pending bool `json:"pending"`
	// ForwardOnly: the domain has no mailboxes, its mail goes elsewhere.
	ForwardOnly bool      `json:"forward_only"`
	CatchAll    string    `json:"catch_all"` // where mail to any other address goes; "" = refused
	Accounts    int       `json:"accounts"`
	Forwards    int       `json:"forwards"`
	CreatedAt   time.Time `json:"created_at"`
}

const mailDomainCols = `d.id, d.org_id, d.name, d.stalwart_id, d.verified_at, d.forward_only, d.catch_all, d.created_at,
	(SELECT COUNT(*) FROM mail_accounts a WHERE a.domain_id = d.id),
	(SELECT COUNT(*) FROM mail_forwards f WHERE f.domain_id = d.id)`

func scanMailDomain(row scanner) (MailDomain, error) {
	var d MailDomain
	var created string
	err := row.Scan(&d.ID, &d.OrgID, &d.Name, &d.StalwartID, &d.VerifiedAt, &d.ForwardOnly, &d.CatchAll, &created, &d.Accounts, &d.Forwards)
	if errors.Is(err, sql.ErrNoRows) {
		return MailDomain{}, ErrNotFound
	}
	d.CreatedAt = parseTime(created)
	d.Pending = d.StalwartID == ""
	return d, err
}

// CreateMailDomain records a domain for the organisation of ctx. ErrConflict when the
// name is taken, by any organisation.
func (s *Store) CreateMailDomain(ctx context.Context, name, stalwartID string, forwardOnly bool) (MailDomain, error) {
	did, ts := id.New(), now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mail_domains (id, org_id, name, stalwart_id, forward_only, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		did, ownerOrg(ctx), name, stalwartID, forwardOnly, ts, ts)
	if err != nil {
		return MailDomain{}, conflict(err)
	}
	return s.GetMailDomain(ctx, did)
}

func (s *Store) GetMailDomain(ctx context.Context, domainID string) (MailDomain, error) {
	return scanMailDomain(s.db.QueryRowContext(ctx, `SELECT `+mailDomainCols+` FROM mail_domains d WHERE d.id = ?`, domainID))
}

// VerifyMailDomain records a pending domain as proven, now on the mail server as stalwartID.
func (s *Store) VerifyMailDomain(ctx context.Context, domainID, stalwartID string) (MailDomain, error) {
	if err := affected(s.db.ExecContext(ctx,
		`UPDATE mail_domains SET stalwart_id = ?, verified_at = ?, updated_at = ? WHERE id = ? AND stalwart_id = ''`,
		stalwartID, now(), now(), domainID)); err != nil {
		return MailDomain{}, err
	}
	return s.GetMailDomain(ctx, domainID)
}

// ForgetStaleMailDomain frees a name held by a domain of any organisation that was never
// proven and was added before the given time. It tells whether one was removed.
func (s *Store) ForgetStaleMailDomain(ctx context.Context, name string, before time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM mail_domains WHERE name = ? AND stalwart_id = '' AND created_at < ?
		 AND NOT EXISTS (SELECT 1 FROM mail_accounts a WHERE a.domain_id = mail_domains.id)
		 AND NOT EXISTS (SELECT 1 FROM mail_forwards f WHERE f.domain_id = mail_domains.id)`,
		name, fmtTime(before))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MailDomainByName finds a domain of any organisation.
func (s *Store) MailDomainByName(ctx context.Context, name string) (MailDomain, error) {
	return scanMailDomain(s.db.QueryRowContext(ctx, `SELECT `+mailDomainCols+` FROM mail_domains d WHERE d.name = ?`, name))
}

// ListMailDomains lists the domains of the organisation of ctx (all of them for the system).
func (s *Store) ListMailDomains(ctx context.Context) ([]MailDomain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mailDomainCols+` FROM mail_domains d WHERE (? = '' OR d.org_id = ?) ORDER BY d.name`, inOrg(ctx)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailDomain{}
	for rows.Next() {
		d, err := scanMailDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateMailDomain sets whether the domain only forwards, and its catch-all.
func (s *Store) UpdateMailDomain(ctx context.Context, domainID string, forwardOnly bool, catchAll string) (MailDomain, error) {
	err := affected(s.db.ExecContext(ctx,
		`UPDATE mail_domains SET forward_only = ?, catch_all = ?, updated_at = ? WHERE id = ?`, forwardOnly, catchAll, now(), domainID))
	if err != nil {
		return MailDomain{}, err
	}
	return s.GetMailDomain(ctx, domainID)
}

// DeleteMailDomain refuses with ErrConflict while the domain has mailboxes or forwards.
func (s *Store) DeleteMailDomain(ctx context.Context, domainID string) error {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM mail_accounts WHERE domain_id = ?) + (SELECT COUNT(*) FROM mail_forwards WHERE domain_id = ?)`,
		domainID, domainID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrConflict
	}
	return affected(s.db.ExecContext(ctx, `DELETE FROM mail_domains WHERE id = ?`, domainID))
}

// Kinds of mail account.
const (
	MailPerson = "person"
	MailApp    = "app"
)

// MailAccount is a mailbox: someone (or an app) who logs in to send and receive.
type MailAccount struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"org_id"`
	DomainID    string    `json:"domain_id"`
	Domain      string    `json:"domain"`
	LocalPart   string    `json:"local_part"`
	Address     string    `json:"address"`
	DisplayName string    `json:"display_name"`
	Kind        string    `json:"kind"`
	QuotaMB     int       `json:"quota_mb"`
	Aliases     []string  `json:"aliases"`
	StalwartID  string    `json:"-"`
	AppID       string    `json:"app_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// MailAccountInput is what a mailbox is made or changed with.
type MailAccountInput struct {
	LocalPart   string
	DisplayName string
	Kind        string
	QuotaMB     int
	Aliases     []string
	AppID       string
}

const mailAccountCols = `a.id, a.org_id, a.domain_id, d.name, a.local_part, a.display_name, a.kind, a.quota_mb,
	a.aliases, a.stalwart_id, a.app_id, a.created_at`

func scanMailAccount(row scanner) (MailAccount, error) {
	var a MailAccount
	var aliases, created string
	err := row.Scan(&a.ID, &a.OrgID, &a.DomainID, &a.Domain, &a.LocalPart, &a.DisplayName, &a.Kind, &a.QuotaMB,
		&aliases, &a.StalwartID, &a.AppID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAccount{}, ErrNotFound
	}
	if err != nil {
		return MailAccount{}, err
	}
	a.Aliases = []string{}
	_ = json.Unmarshal([]byte(aliases), &a.Aliases)
	a.Address = a.LocalPart + "@" + a.Domain
	a.CreatedAt = parseTime(created)
	return a, nil
}

// CreateMailAccount records a mailbox on a domain, in the domain's organisation.
func (s *Store) CreateMailAccount(ctx context.Context, domainID string, in MailAccountInput, stalwartID string) (MailAccount, error) {
	d, err := s.GetMailDomain(ctx, domainID)
	if err != nil {
		return MailAccount{}, err
	}
	if in.Kind == "" {
		in.Kind = MailPerson
	}
	aid, ts := id.New(), now()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO mail_accounts (id, org_id, domain_id, local_part, display_name, kind, quota_mb, aliases, stalwart_id, app_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		aid, d.OrgID, d.ID, in.LocalPart, in.DisplayName, in.Kind, in.QuotaMB, jsonList(in.Aliases), stalwartID, in.AppID, ts, ts)
	if err != nil {
		return MailAccount{}, conflict(err)
	}
	return s.GetMailAccount(ctx, aid)
}

func (s *Store) GetMailAccount(ctx context.Context, accountID string) (MailAccount, error) {
	return scanMailAccount(s.db.QueryRowContext(ctx,
		`SELECT `+mailAccountCols+` FROM mail_accounts a JOIN mail_domains d ON d.id = a.domain_id WHERE a.id = ?`, accountID))
}

// ListMailAccounts lists the mailboxes of a domain, or of the organisation of ctx with
// domainID "".
func (s *Store) ListMailAccounts(ctx context.Context, domainID string) ([]MailAccount, error) {
	args := append([]any{domainID, domainID}, inOrg(ctx)...)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+mailAccountCols+` FROM mail_accounts a JOIN mail_domains d ON d.id = a.domain_id
		 WHERE (? = '' OR a.domain_id = ?) AND (? = '' OR a.org_id = ?) ORDER BY d.name, a.local_part`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailAccount{}
	for rows.Next() {
		a, err := scanMailAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpdateMailAccount changes the display name, quota and aliases.
func (s *Store) UpdateMailAccount(ctx context.Context, accountID string, in MailAccountInput) (MailAccount, error) {
	err := affected(s.db.ExecContext(ctx,
		`UPDATE mail_accounts SET display_name = ?, quota_mb = ?, aliases = ?, updated_at = ? WHERE id = ?`,
		in.DisplayName, in.QuotaMB, jsonList(in.Aliases), now(), accountID))
	if err != nil {
		return MailAccount{}, err
	}
	return s.GetMailAccount(ctx, accountID)
}

func (s *Store) DeleteMailAccount(ctx context.Context, accountID string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM mail_accounts WHERE id = ?`, accountID))
}

// MailAppLink is an app that sends as a mailbox, with an app password of its own.
type MailAppLink struct {
	AppID         string    `json:"app_id"`
	AccountID     string    `json:"account_id"`
	AppPasswordID string    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
}

// SetMailAppLink records (or replaces) the mailbox an app sends as.
func (s *Store) SetMailAppLink(ctx context.Context, l MailAppLink) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mail_app_links (app_id, account_id, app_password_id, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(app_id) DO UPDATE SET account_id = excluded.account_id, app_password_id = excluded.app_password_id, created_at = excluded.created_at`,
		l.AppID, l.AccountID, l.AppPasswordID, now())
	return err
}

// GetMailAppLink is the mailbox the app sends as; ErrNotFound when it sends none.
func (s *Store) GetMailAppLink(ctx context.Context, appID string) (MailAppLink, error) {
	var l MailAppLink
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT app_id, account_id, app_password_id, created_at FROM mail_app_links WHERE app_id = ?`, appID).
		Scan(&l.AppID, &l.AccountID, &l.AppPasswordID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAppLink{}, ErrNotFound
	}
	l.CreatedAt = parseTime(created)
	return l, err
}

// MailAppLinks lists the apps that send as the mailbox.
func (s *Store) MailAppLinks(ctx context.Context, accountID string) ([]MailAppLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT app_id, account_id, app_password_id, created_at FROM mail_app_links WHERE account_id = ? ORDER BY created_at`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailAppLink{}
	for rows.Next() {
		var l MailAppLink
		var created string
		if err := rows.Scan(&l.AppID, &l.AccountID, &l.AppPasswordID, &created); err != nil {
			return nil, err
		}
		l.CreatedAt = parseTime(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMailAppLink(ctx context.Context, appID string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM mail_app_links WHERE app_id = ?`, appID))
}

// MailForward is an address that delivers to others, on the server or elsewhere.
type MailForward struct {
	ID         string    `json:"id"`
	OrgID      string    `json:"org_id"`
	DomainID   string    `json:"domain_id"`
	LocalPart  string    `json:"local_part"`
	Address    string    `json:"address"`
	Recipients []string  `json:"to"`
	StalwartID string    `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
}

const mailForwardCols = `f.id, f.org_id, f.domain_id, d.name, f.local_part, f.recipients, f.stalwart_id, f.created_at`

func scanMailForward(row scanner) (MailForward, error) {
	var f MailForward
	var domain, to, created string
	err := row.Scan(&f.ID, &f.OrgID, &f.DomainID, &domain, &f.LocalPart, &to, &f.StalwartID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return MailForward{}, ErrNotFound
	}
	if err != nil {
		return MailForward{}, err
	}
	f.Recipients = []string{}
	_ = json.Unmarshal([]byte(to), &f.Recipients)
	f.Address = f.LocalPart + "@" + domain
	f.CreatedAt = parseTime(created)
	return f, nil
}

// CreateMailForward records a forward on a domain, in the domain's organisation.
func (s *Store) CreateMailForward(ctx context.Context, domainID, localPart string, to []string, stalwartID string) (MailForward, error) {
	d, err := s.GetMailDomain(ctx, domainID)
	if err != nil {
		return MailForward{}, err
	}
	fid, ts := id.New(), now()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO mail_forwards (id, org_id, domain_id, local_part, recipients, stalwart_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		fid, d.OrgID, d.ID, localPart, jsonList(to), stalwartID, ts, ts)
	if err != nil {
		return MailForward{}, conflict(err)
	}
	return s.GetMailForward(ctx, fid)
}

func (s *Store) GetMailForward(ctx context.Context, forwardID string) (MailForward, error) {
	return scanMailForward(s.db.QueryRowContext(ctx,
		`SELECT `+mailForwardCols+` FROM mail_forwards f JOIN mail_domains d ON d.id = f.domain_id WHERE f.id = ?`, forwardID))
}

// ListMailForwards lists the forwards of a domain.
func (s *Store) ListMailForwards(ctx context.Context, domainID string) ([]MailForward, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+mailForwardCols+` FROM mail_forwards f JOIN mail_domains d ON d.id = f.domain_id
		 WHERE f.domain_id = ? ORDER BY f.local_part`, domainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailForward{}
	for rows.Next() {
		f, err := scanMailForward(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) SetMailForward(ctx context.Context, forwardID string, to []string) (MailForward, error) {
	err := affected(s.db.ExecContext(ctx, `UPDATE mail_forwards SET recipients = ?, updated_at = ? WHERE id = ?`, jsonList(to), now(), forwardID))
	if err != nil {
		return MailForward{}, err
	}
	return s.GetMailForward(ctx, forwardID)
}

func (s *Store) DeleteMailForward(ctx context.Context, forwardID string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM mail_forwards WHERE id = ?`, forwardID))
}

// MailForwardSenders are, across every organisation, the addresses of the forwards and
// the forward-only domains on the mail server: mail sent on through them leaves with
// that address as its sender, so the receiver checks SPF against the forwarding domain.
func (s *Store) MailForwardSenders(ctx context.Context) (addresses, domains []string, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.local_part || '@' || d.name FROM mail_forwards f JOIN mail_domains d ON d.id = f.domain_id
		 WHERE d.stalwart_id <> '' ORDER BY 1`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, nil, err
		}
		addresses = append(addresses, a)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows2, err := s.db.QueryContext(ctx, `SELECT name FROM mail_domains WHERE forward_only AND stalwart_id <> '' ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var d string
		if err := rows2.Scan(&d); err != nil {
			return nil, nil, err
		}
		domains = append(domains, d)
	}
	return addresses, domains, rows2.Err()
}

// SaveAppMail changes the mailbox link and its SMTP settings in one transaction.
func (s *Store) SaveAppMail(ctx context.Context, id string, input AppInput, previous string, next *MailAppLink) error {
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)
	scoped := FromConn(tx, s.begin, s.box)
	current, err := scoped.GetMailAppLink(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if current.AppPasswordID != previous {
		return ErrConflict
	}
	if next == nil {
		if err := scoped.DeleteMailAppLink(ctx, id); err != nil {
			return err
		}
	} else if err := scoped.SetMailAppLink(ctx, *next); err != nil {
		return err
	}
	if _, err := scoped.UpdateApp(ctx, id, input); err != nil {
		return err
	}
	return tx.Commit()
}
