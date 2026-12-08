// Package mail runs the panel's mail server (Stalwart) and talks to it.
//
// Stalwart v1 is managed through JMAP: every object (domain, account, certificate,
// listener) is a JMAP type under urn:stalwart:jmap, read and written with /get, /query
// and /set, as one HTTP request with Basic auth. This file is that client: only the calls
// the panel needs, with the request shapes checked against Stalwart 1.2.4.
package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var using = []string{"urn:ietf:params:jmap:core", "urn:stalwart:jmap"}

// Client calls Stalwart's admin API.
type Client struct {
	BaseURL  string // http://<container>:8080, on the shared network
	User     string
	Password string
	HTTP     *http.Client

	mu      sync.Mutex
	account string // the admin's JMAP account id, read from the session once
}

// Error is a JMAP error: a method that failed, or one object a /set refused.
type Error struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Properties  []string `json:"properties,omitempty"`
}

func (e *Error) Error() string {
	msg := "mail server: " + e.Type
	if e.Description != "" {
		msg += ": " + e.Description
	}
	if len(e.Properties) > 0 {
		msg += " (" + strings.Join(e.Properties, ", ") + ")"
	}
	return msg
}

// ErrUnauthorized is a refused login: wrong or changed admin credentials.
var ErrUnauthorized = errors.New("mail server: the admin login was refused")

// IsType reports whether err is a JMAP error of that type (notFound, objectIsLinked, …).
func IsType(err error, typ string) bool {
	var e *Error
	return errors.As(err, &e) && e.Type == typ
}

type invocation struct {
	name string
	args map[string]any
}

// call is one method call; invoke gives it its position as id.
func call(name string, args map[string]any) invocation { return invocation{name, args} }

type response struct {
	name string
	args json.RawMessage
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.BaseURL, "/")+path, rd)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.User, c.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("mail server: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("mail server: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode >= 300:
		var p struct {
			Type   string `json:"type"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(raw, &p) == nil && (p.Type != "" || p.Detail != "") {
			return nil, &Error{Type: strings.TrimPrefix(p.Type, "urn:ietf:params:jmap:error:"), Description: p.Detail}
		}
		return nil, fmt.Errorf("mail server: HTTP %d", resp.StatusCode)
	}
	return raw, nil
}

var accountRe = regexp.MustCompile(`"urn:stalwart:jmap"\s*:\s*"([^"]+)"`)

// Account is the admin's JMAP account id, which every call names.
func (c *Client) Account(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.account != "" {
		return c.account, nil
	}
	raw, err := c.do(ctx, http.MethodGet, "/jmap/session", nil)
	if err != nil {
		return "", err
	}
	var s struct {
		PrimaryAccounts map[string]string `json:"primaryAccounts"`
	}
	id := ""
	if json.Unmarshal(raw, &s) == nil {
		id = s.PrimaryAccounts["urn:stalwart:jmap"]
	} else if i := bytes.Index(raw, []byte(`"primaryAccounts"`)); i >= 0 {
		if m := accountRe.FindSubmatch(raw[i:]); m != nil {
			id = string(m[1])
		}
	}
	if id == "" {
		return "", errors.New("mail server: the session names no admin account")
	}
	c.account = id
	return id, nil
}

// Ready reports whether the admin API answers with the credentials.
func (c *Client) Ready(ctx context.Context) error {
	_, err := c.Account(ctx)
	return err
}

// invoke runs the calls in one request and returns their responses in order. A method
// error fails the whole call.
func (c *Client) invoke(ctx context.Context, calls ...invocation) ([]response, error) {
	account, err := c.Account(ctx)
	if err != nil {
		return nil, err
	}
	list := make([][3]any, len(calls))
	for i, inv := range calls {
		args := map[string]any{"accountId": account}
		for k, v := range inv.args {
			args[k] = v
		}
		list[i] = [3]any{inv.name, args, strconv.Itoa(i)}
	}
	body, err := json.Marshal(map[string]any{"using": using, "methodCalls": list})
	if err != nil {
		return nil, err
	}
	raw, err := c.do(ctx, http.MethodPost, "/jmap/", body)
	if err != nil {
		return nil, err
	}
	var out struct {
		MethodResponses [][3]json.RawMessage `json:"methodResponses"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("mail server: unreadable answer: %w", err)
	}
	res := make([]response, 0, len(out.MethodResponses))
	for _, mr := range out.MethodResponses {
		var name string
		if err := json.Unmarshal(mr[0], &name); err != nil {
			return nil, fmt.Errorf("mail server: unreadable answer: %w", err)
		}
		if name == "error" {
			e := &Error{}
			_ = json.Unmarshal(mr[1], e)
			return nil, e
		}
		res = append(res, response{name, mr[1]})
	}
	if len(res) != len(calls) {
		return nil, fmt.Errorf("mail server: %d answers to %d calls", len(res), len(calls))
	}
	return res, nil
}

// setResult is the answer to a /set.
type setResult struct {
	Created map[string]struct {
		ID string `json:"id"`
	} `json:"created"`
	NotCreated   map[string]*Error `json:"notCreated"`
	NotUpdated   map[string]*Error `json:"notUpdated"`
	NotDestroyed map[string]*Error `json:"notDestroyed"`
}

func (r setResult) err() error {
	for _, m := range []map[string]*Error{r.NotCreated, r.NotUpdated, r.NotDestroyed} {
		for _, e := range m {
			return e
		}
	}
	return nil
}

func decodeSet(r response) (setResult, error) {
	var s setResult
	if err := json.Unmarshal(r.args, &s); err != nil {
		return s, fmt.Errorf("mail server: unreadable %s answer: %w", r.name, err)
	}
	return s, s.err()
}

// set runs one /set and fails on any object it refused.
func (c *Client) set(ctx context.Context, typ string, args map[string]any) (setResult, error) {
	res, err := c.invoke(ctx, call(typ+"/set", args))
	if err != nil {
		return setResult{}, err
	}
	return decodeSet(res[0])
}

// create makes one object and returns its id.
func (c *Client) create(ctx context.Context, typ string, obj map[string]any) (string, error) {
	s, err := c.set(ctx, typ, map[string]any{"create": map[string]any{"n": obj}})
	if err != nil {
		return "", err
	}
	id := s.Created["n"].ID
	if id == "" {
		return "", fmt.Errorf("mail server: %s was not created", typ)
	}
	return id, nil
}

func (c *Client) update(ctx context.Context, typ, id string, patch map[string]any) error {
	_, err := c.set(ctx, typ, map[string]any{"update": map[string]any{id: patch}})
	return err
}

func (c *Client) destroy(ctx context.Context, typ string, ids ...string) error {
	_, err := c.set(ctx, typ, map[string]any{"destroy": ids})
	return err
}

// get reads objects by id into out (a pointer to a slice).
func (c *Client) get(ctx context.Context, typ string, ids []string, props []string, out any) error {
	args := map[string]any{"ids": ids}
	if props != nil {
		args["properties"] = props
	}
	res, err := c.invoke(ctx, call(typ+"/get", args))
	if err != nil {
		return err
	}
	var g struct {
		List     json.RawMessage `json:"list"`
		NotFound []string        `json:"notFound"`
	}
	if err := json.Unmarshal(res[0].args, &g); err != nil {
		return fmt.Errorf("mail server: unreadable %s/get answer: %w", typ, err)
	}
	if len(g.NotFound) > 0 {
		return &Error{Type: "notFound", Description: typ + " " + strings.Join(g.NotFound, ", ")}
	}
	return json.Unmarshal(g.List, out)
}

func (c *Client) query(ctx context.Context, typ string, filter map[string]any) ([]string, error) {
	args := map[string]any{}
	if filter != nil {
		args["filter"] = filter
	}
	res, err := c.invoke(ctx, call(typ+"/query", args))
	if err != nil {
		return nil, err
	}
	var q struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(res[0].args, &q); err != nil {
		return nil, fmt.Errorf("mail server: unreadable %s/query answer: %w", typ, err)
	}
	return q.IDs, nil
}

// list is how JMAP here writes a list: a map keyed by position.
func list[T any](items []T) map[string]T {
	m := make(map[string]T, len(items))
	for i, it := range items {
		m[strconv.Itoa(i)] = it
	}
	return m
}

// ---- Bootstrap

// Bootstrap finishes the first setup of a server started in bootstrap mode (with
// STALWART_RECOVERY_ADMIN): sets its hostname and first domain, and returns the admin it
// made. The server must restart afterwards to leave bootstrap mode.
func (c *Client) Bootstrap(ctx context.Context, hostname, domain string) (user, secret string, err error) {
	res, err := c.invoke(ctx, call("x:Bootstrap/set", map[string]any{"update": map[string]any{"singleton": map[string]any{
		"defaultHostname": hostname, "defaultDomain": domain, "requestTlsCertificate": false,
	}}}))
	if err != nil {
		return "", "", err
	}
	var s struct {
		Updated    map[string]struct{ Username, Secret string } `json:"updated"`
		NotUpdated map[string]*Error                            `json:"notUpdated"`
	}
	if err := json.Unmarshal(res[0].args, &s); err != nil {
		return "", "", fmt.Errorf("mail server: unreadable bootstrap answer: %w", err)
	}
	if e := s.NotUpdated["singleton"]; e != nil {
		return "", "", e
	}
	got := s.Updated["singleton"]
	if got.Username == "" || got.Secret == "" {
		return "", "", errors.New("mail server: the bootstrap returned no admin")
	}
	return got.Username, got.Secret, nil
}

// ---- Server settings

// Listener is a port the server takes connections on.
type Listener struct {
	ID          string          `json:"id,omitempty"`
	Name        string          `json:"name"`
	Bind        map[string]bool `json:"bind"`
	Protocol    string          `json:"protocol"`
	ImplicitTLS bool            `json:"implicitTls"`
}

func (c *Client) Listeners(ctx context.Context) ([]Listener, error) {
	ids, err := c.query(ctx, "x:NetworkListener", nil)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var out []Listener
	err = c.get(ctx, "x:NetworkListener", ids, []string{"name", "bind", "protocol", "implicitTls"}, &out)
	return out, err
}

// AddListener adds a listener; it starts taking connections after a restart.
func (c *Client) AddListener(ctx context.Context, l Listener) (string, error) {
	return c.create(ctx, "x:NetworkListener", map[string]any{
		"name": l.Name, "bind": l.Bind, "protocol": l.Protocol, "implicitTls": l.ImplicitTLS,
	})
}

func certObject(certPEM, keyPEM string) map[string]any {
	return map[string]any{
		"certificate": map[string]any{"@type": "Text", "value": certPEM},
		"privateKey":  map[string]any{"@type": "Text", "secret": keyPEM},
	}
}

// SetCertificate stores the TLS certificate (PEM) the server presents: creates it, or
// replaces the one with id, makes it the default and reloads certificates, without a
// restart. Returns the certificate's id.
func (c *Client) SetCertificate(ctx context.Context, id, certPEM, keyPEM string) (string, error) {
	if id != "" {
		err := c.update(ctx, "x:Certificate", id, certObject(certPEM, keyPEM))
		if err == nil {
			return id, c.Action(ctx, "ReloadTlsCertificates")
		}
		if !IsType(err, "notFound") {
			return "", err
		}
	}
	id, err := c.create(ctx, "x:Certificate", certObject(certPEM, keyPEM))
	if err != nil {
		return "", err
	}
	if err := c.update(ctx, "x:SystemSettings", "singleton", map[string]any{"defaultCertificateId": id}); err != nil {
		return "", err
	}
	return id, c.Action(ctx, "ReloadTlsCertificates")
}

// Action runs a server action: ReloadSettings, ReloadTlsCertificates, …
func (c *Client) Action(ctx context.Context, name string) error {
	_, err := c.create(ctx, "x:Action", map[string]any{"@type": name})
	return err
}

// ---- Domains

// Domain is a mail domain on the server.
type Domain struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enable   bool   `json:"enable"`
	ZoneFile string `json:"dnsZoneFile"`
}

// CreateDomain adds a domain; the server makes its DKIM keys.
func (c *Client) CreateDomain(ctx context.Context, name string) (string, error) {
	id, err := c.create(ctx, "x:Domain", map[string]any{"name": name})
	if err != nil {
		return "", err
	}
	if err := c.KeepDKIM(ctx, id); err != nil {
		_ = c.DeleteDomain(context.WithoutCancel(ctx), id)
		return "", err
	}
	return id, nil
}

func (c *Client) Domain(ctx context.Context, id string) (Domain, error) {
	var out []Domain
	if err := c.get(ctx, "x:Domain", []string{id}, []string{"name", "enable", "dnsZoneFile"}, &out); err != nil {
		return Domain{}, err
	}
	if len(out) != 1 {
		return Domain{}, &Error{Type: "notFound", Description: "x:Domain " + id}
	}
	return out[0], nil
}

// FindDomain returns the id of the domain called name, or "".
func (c *Client) FindDomain(ctx context.Context, name string) (string, error) {
	ids, err := c.query(ctx, "x:Domain", map[string]any{"name": name})
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// DeleteDomain removes a domain and its DKIM keys, which otherwise keep it linked. Its
// accounts must be gone first.
func (c *Client) DeleteDomain(ctx context.Context, id string) error {
	// Checked first: the server would refuse the domain only after the keys are gone.
	accounts, err := c.DomainAccounts(ctx, id)
	if err != nil {
		return err
	}
	if len(accounts) > 0 {
		return &Error{Type: "objectIsLinked", Description: "the domain still has mailboxes"}
	}
	forwards, err := c.Forwards(ctx, id)
	if err != nil {
		return err
	}
	if len(forwards) > 0 {
		return &Error{Type: "objectIsLinked", Description: "the domain still has forwards"}
	}
	res, err := c.invoke(ctx,
		call("x:DkimSignature/query", map[string]any{"filter": map[string]any{"domainId": id}}),
		call("x:DkimSignature/set", map[string]any{"#destroy": map[string]any{"resultOf": "0", "name": "x:DkimSignature/query", "path": "/ids"}}),
		call("x:Domain/set", map[string]any{"destroy": []string{id}}),
	)
	if err != nil {
		return err
	}
	if _, err := decodeSet(res[1]); err != nil {
		return err
	}
	if _, err := decodeSet(res[2]); err != nil && !IsType(err, "notFound") {
		return err
	}
	return nil
}

// ---- Accounts

// Alias is another address that delivers to an account.
type Alias struct {
	Name     string `json:"name"`
	DomainID string `json:"domainId"`
}

// NewAccount is what CreateAccount needs.
type NewAccount struct {
	Name        string
	DomainID    string
	Description string
	Password    string
	QuotaBytes  int64 // 0 = no limit
	Aliases     []Alias
}

func password(secret string) map[string]map[string]any {
	return list([]map[string]any{{"@type": "Password", "secret": secret}})
}

func (c *Client) CreateAccount(ctx context.Context, a NewAccount) (string, error) {
	obj := map[string]any{
		"@type": "User", "name": a.Name, "domainId": a.DomainID,
		"credentials": password(a.Password),
	}
	if a.Description != "" {
		obj["description"] = a.Description
	}
	if a.QuotaBytes > 0 {
		obj["quotas"] = map[string]any{"maxDiskQuota": a.QuotaBytes}
	}
	if len(a.Aliases) > 0 {
		obj["aliases"] = list(a.Aliases)
	}
	return c.create(ctx, "x:Account", obj)
}

// SetPassword replaces the account's passwords with this one.
// SetPassword changes the account's password. Only its secret is patched: replacing the
// credentials would drop the account's app passwords too.
func (c *Client) SetPassword(ctx context.Context, id, secret string) error {
	var out []struct {
		Credentials map[string]struct {
			Type string `json:"@type"`
		} `json:"credentials"`
	}
	if err := c.get(ctx, "x:Account", []string{id}, []string{"credentials"}, &out); err != nil {
		return err
	}
	if len(out) == 1 {
		for key, cred := range out[0].Credentials {
			if cred.Type == "Password" {
				return c.update(ctx, "x:Account", id, map[string]any{"credentials/" + key + "/secret": secret})
			}
		}
	}
	return c.update(ctx, "x:Account", id, map[string]any{"credentials": password(secret)})
}

// AppPassword is a second password of an account, for one device or app; the server
// makes its secret, which is readable only when it is made.
type AppPassword struct {
	ID          string    `json:"id"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// An account's own JMAP account is its id: app passwords live there.

// AppPasswords lists the account's app passwords.
func (c *Client) AppPasswords(ctx context.Context, accountID string) ([]AppPassword, error) {
	res, err := c.invoke(ctx, call("x:AppPassword/get", map[string]any{"accountId": accountID, "ids": nil,
		"properties": []string{"description", "createdAt"}}))
	if err != nil {
		return nil, err
	}
	var g struct {
		List []struct {
			ID          string    `json:"id"`
			Description string    `json:"description"`
			CreatedAt   time.Time `json:"createdAt"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0].args, &g); err != nil {
		return nil, fmt.Errorf("mail server: unreadable x:AppPassword/get answer: %w", err)
	}
	out := make([]AppPassword, 0, len(g.List))
	for _, p := range g.List {
		out = append(out, AppPassword{ID: p.ID, Description: p.Description, CreatedAt: p.CreatedAt})
	}
	return out, nil
}

// CreateAppPassword makes an app password and returns its id and secret.
func (c *Client) CreateAppPassword(ctx context.Context, accountID, description string) (id, secret string, err error) {
	res, err := c.invoke(ctx, call("x:AppPassword/set", map[string]any{"accountId": accountID,
		"create": map[string]any{"n": map[string]any{"description": description}}}))
	if err != nil {
		return "", "", err
	}
	var s struct {
		Created    map[string]struct{ ID, Secret string } `json:"created"`
		NotCreated map[string]*Error                      `json:"notCreated"`
	}
	if err := json.Unmarshal(res[0].args, &s); err != nil {
		return "", "", fmt.Errorf("mail server: unreadable x:AppPassword/set answer: %w", err)
	}
	if e := s.NotCreated["n"]; e != nil {
		return "", "", e
	}
	got := s.Created["n"]
	if got.ID == "" || got.Secret == "" {
		return "", "", errors.New("mail server: the app password was not made")
	}
	return got.ID, got.Secret, nil
}

func (c *Client) DeleteAppPassword(ctx context.Context, accountID, id string) error {
	res, err := c.invoke(ctx, call("x:AppPassword/set", map[string]any{"accountId": accountID, "destroy": []string{id}}))
	if err != nil {
		return err
	}
	if _, err := decodeSet(res[0]); err != nil && !IsType(err, "notFound") {
		return err
	}
	return nil
}

// SetAliases replaces the account's aliases.
func (c *Client) SetAliases(ctx context.Context, id string, aliases []Alias) error {
	return c.update(ctx, "x:Account", id, map[string]any{"aliases": list(aliases)})
}

// SetQuota sets the disk quota; 0 removes it.
func (c *Client) SetQuota(ctx context.Context, id string, bytes int64) error {
	quotas := map[string]any{}
	if bytes > 0 {
		quotas["maxDiskQuota"] = bytes
	}
	return c.update(ctx, "x:Account", id, map[string]any{"quotas": quotas})
}

// SetDescription sets the display name.
func (c *Client) SetDescription(ctx context.Context, id, description string) error {
	var v any = description
	if description == "" {
		v = nil
	}
	return c.update(ctx, "x:Account", id, map[string]any{"description": v})
}

func (c *Client) DeleteAccount(ctx context.Context, id string) error {
	err := c.destroy(ctx, "x:Account", id)
	if IsType(err, "notFound") {
		return nil
	}
	return err
}

// Usage returns the disk use of accounts, by id. Missing accounts are left out.
func (c *Client) Usage(ctx context.Context, ids []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	res, err := c.invoke(ctx, call("x:Account/get", map[string]any{"ids": ids, "properties": []string{"usedDiskQuota"}}))
	if err != nil {
		return nil, err
	}
	var g struct {
		List []struct {
			ID   string `json:"id"`
			Used int64  `json:"usedDiskQuota"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0].args, &g); err != nil {
		return nil, fmt.Errorf("mail server: unreadable x:Account/get answer: %w", err)
	}
	for _, a := range g.List {
		out[a.ID] = a.Used
	}
	return out, nil
}

// DomainAccounts lists the ids of a domain's accounts.
func (c *Client) DomainAccounts(ctx context.Context, domainID string) ([]string, error) {
	return c.query(ctx, "x:Account", map[string]any{"domainId": domainID})
}

// ---- Forwards and catch-all

// dkimForever is how long a domain keeps its DKIM keys: the server rotates them every 90
// days by default, under new selectors, and the records published by hand would go stale.
const dkimForever int64 = 100 * 365 * 24 * 3600 * 1000 // ms

// KeepDKIM stops the domain's DKIM keys from rotating.
func (c *Client) KeepDKIM(ctx context.Context, domainID string) error {
	return c.update(ctx, "x:Domain", domainID, map[string]any{"dkimManagement/rotateAfter": dkimForever})
}

// DomainIDs lists the server's domains.
func (c *Client) DomainIDs(ctx context.Context) ([]string, error) {
	return c.query(ctx, "x:Domain", nil)
}

// SetCatchAll sends mail for any address of the domain that nothing else takes to addr,
// on the domain or elsewhere; "" turns it off.
func (c *Client) SetCatchAll(ctx context.Context, domainID, addr string) error {
	var v any
	if addr != "" {
		v = addr
	}
	return c.update(ctx, "x:Domain", domainID, map[string]any{"catchAllAddress": v})
}

// Forward is an address that delivers to other addresses, here or elsewhere (a mailing
// list on the server). The message keeps its sender: the server has no SRS, so it passes
// DMARC at the receiver through the sender's own DKIM signature.
type Forward struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	DomainID   string          `json:"domainId"`
	Recipients map[string]bool `json:"recipients"`
}

func recipientSet(to []string) map[string]bool {
	out := make(map[string]bool, len(to))
	for _, t := range to {
		out[t] = true
	}
	return out
}

// CreateForward makes name@domain deliver to the addresses in to.
func (c *Client) CreateForward(ctx context.Context, name, domainID string, to []string) (string, error) {
	return c.create(ctx, "x:MailingList", map[string]any{"name": name, "domainId": domainID, "recipients": recipientSet(to)})
}

// SetForward replaces where a forward delivers.
func (c *Client) SetForward(ctx context.Context, id string, to []string) error {
	return c.update(ctx, "x:MailingList", id, map[string]any{"recipients": recipientSet(to)})
}

func (c *Client) DeleteForward(ctx context.Context, id string) error {
	return c.destroy(ctx, "x:MailingList", id)
}

// Forwards lists the forwards of a domain ("" for all).
func (c *Client) Forwards(ctx context.Context, domainID string) ([]Forward, error) {
	var all []Forward
	if err := c.get(ctx, "x:MailingList", nil, []string{"name", "domainId", "recipients"}, &all); err != nil {
		return nil, err
	}
	out := []Forward{}
	for _, f := range all {
		if domainID == "" || f.DomainID == domainID {
			out = append(out, f)
		}
	}
	return out, nil
}

// ---- Relay

// RelayRoute is the name of the outbound route the panel makes for a relay.
const RelayRoute = "dokyr-relay"

// Relay is an outside SMTP server outgoing mail is handed to.
type Relay struct {
	Host     string
	Port     int
	TLS      bool // TLS from the start; else STARTTLS
	Username string
	Password string
}

// SetRelay sends mail for other domains through r, or straight to each recipient's MX
// again when r is nil. Mail to the server's own domains stays local either way.
func (c *Client) SetRelay(ctx context.Context, r *Relay) error {
	var routes []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.get(ctx, "x:MtaRoute", nil, []string{"name"}, &routes); err != nil {
		return err
	}
	existing := ""
	for _, rt := range routes {
		if rt.Name == RelayRoute {
			existing = rt.ID
		}
	}
	route := "'mx'"
	if r != nil {
		auth := map[string]any{"@type": "None"}
		if r.Username != "" {
			auth = map[string]any{"@type": "Basic", "username": r.Username, "secret": map[string]any{"@type": "Value", "secret": r.Password}}
		}
		obj := map[string]any{"host": r.Host, "port": r.Port, "protocol": "smtp", "implicitTls": r.TLS, "allowInvalidCerts": false, "auth": auth}
		if existing != "" {
			if err := c.update(ctx, "x:MtaRoute", existing, obj); err != nil {
				return err
			}
		} else {
			obj["@type"], obj["name"], obj["description"] = "Relay", RelayRoute, "Relay set by the panel"
			if _, err := c.create(ctx, "x:MtaRoute", obj); err != nil {
				return err
			}
		}
		route = "'" + RelayRoute + "'"
	}
	if err := c.update(ctx, "x:MtaOutboundStrategy", "singleton", map[string]any{"route": map[string]any{
		"match": map[string]any{"0": map[string]any{"if": "is_local_domain(rcpt_domain)", "then": "'local'"}},
		"else":  route,
	}}); err != nil {
		return err
	}
	if r == nil && existing != "" {
		if err := c.destroy(ctx, "x:MtaRoute", existing); err != nil {
			return err
		}
	}
	return c.Action(ctx, "ReloadSettings")
}

// ---- Queue

// QueuedMessage is a message waiting on the server to be delivered.
type QueuedMessage struct {
	ID         string                     `json:"id"`
	ReturnPath string                     `json:"returnPath"`
	CreatedAt  time.Time                  `json:"createdAt"`
	NextRetry  *time.Time                 `json:"nextRetry"`
	Size       int64                      `json:"size"`
	Recipients map[string]QueuedRecipient `json:"recipients"`
}

// QueuedRecipient is one recipient of a queued message and how its delivery goes.
type QueuedRecipient struct {
	RetryCount int `json:"retryCount"`
	Expires    struct {
		ExpiresAt *time.Time `json:"expiresAt"`
	} `json:"expires"`
	Status struct {
		Type             string `json:"@type"` // Scheduled, Completed, TemporaryFailure, PermanentFailure
		ErrorType        string `json:"errorType"`
		ErrorMessage     string `json:"errorMessage"`
		ResponseHostname string `json:"responseHostname"`
		ResponseCode     *int   `json:"responseCode"`
		ResponseMessage  string `json:"responseMessage"`
	} `json:"status"`
}

// Queue lists the messages waiting to be delivered.
func (c *Client) Queue(ctx context.Context) ([]QueuedMessage, error) {
	ids, err := c.query(ctx, "x:QueuedMessage", nil)
	if err != nil || len(ids) == 0 {
		return []QueuedMessage{}, err
	}
	var out []QueuedMessage
	if err := c.get(ctx, "x:QueuedMessage", ids, []string{"returnPath", "createdAt", "nextRetry", "size", "recipients"}, &out); err != nil {
		var e *Error
		if !errors.As(err, &e) || e.Type != "notFound" {
			return nil, err
		}
		// Delivered between the two calls: read what is left.
		out = nil
		for _, id := range ids {
			var one []QueuedMessage
			if err := c.get(ctx, "x:QueuedMessage", []string{id}, []string{"returnPath", "createdAt", "nextRetry", "size", "recipients"}, &one); err == nil {
				out = append(out, one...)
			}
		}
	}
	return out, nil
}

// QueuedMessageByID reads one queued message.
func (c *Client) QueuedMessageByID(ctx context.Context, id string) (QueuedMessage, error) {
	var out []QueuedMessage
	if err := c.get(ctx, "x:QueuedMessage", []string{id}, []string{"returnPath", "createdAt", "nextRetry", "size", "recipients"}, &out); err != nil {
		return QueuedMessage{}, err
	}
	if len(out) != 1 {
		return QueuedMessage{}, &Error{Type: "notFound", Description: "x:QueuedMessage " + id}
	}
	return out[0], nil
}

// RetryQueued tries to deliver a queued message now.
func (c *Client) RetryQueued(ctx context.Context, id string) error {
	return c.update(ctx, "x:QueuedMessage", id, map[string]any{"nextRetry": time.Now().UTC().Format(time.RFC3339)})
}

// DeleteQueued drops a queued message: it is not delivered and no bounce is sent.
func (c *Client) DeleteQueued(ctx context.Context, id string) error {
	return c.destroy(ctx, "x:QueuedMessage", id)
}

// ---- Forwarded mail's sender

// ForwardScript is the name of the system Sieve script that gives forwarded mail the
// forwarding address as its envelope sender.
const ForwardScript = "dokyr-forwards"

// ForwardSieve is the script for these forward addresses and forward-only domains: mail
// to one of them leaves with that address as its envelope sender (what SRS does, without
// the bounce address encoding), so SPF passes for the forwarding domain at the receiver.
// Bounces (an empty sender) are left alone. "" when there is nothing to rewrite.
func ForwardSieve(addresses, domains []string) string {
	if len(addresses) == 0 && len(domains) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("require [\"variables\", \"envelope\"];\n# Made by the panel: forwarded mail is sent as the forwarding address.\nif not envelope :is \"from\" \"\" {\n")
	first := true
	branch := func() string {
		if first {
			first = false
			return "  if "
		}
		return "  elsif "
	}
	for _, a := range addresses {
		fmt.Fprintf(&b, "%senvelope :is \"to\" %q {\n    set \"envelope.from\" %q;\n  }", branch(), a, a)
		b.WriteString("\n")
	}
	for _, d := range domains {
		fmt.Fprintf(&b, "%senvelope :domain :is \"to\" %q {\n    if envelope :matches \"to\" \"*\" { set \"envelope.from\" \"${1}\"; }\n  }", branch(), d)
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// SetForwardSieve runs the script on every recipient of incoming mail, or stops when
// it is "".
func (c *Client) SetForwardSieve(ctx context.Context, script string) error {
	var scripts []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.get(ctx, "x:SieveSystemScript", nil, []string{"name"}, &scripts); err != nil {
		return err
	}
	existing := ""
	for _, s := range scripts {
		if s.Name == ForwardScript {
			existing = s.ID
		}
	}
	use := "false"
	switch {
	case script != "" && existing != "":
		if err := c.update(ctx, "x:SieveSystemScript", existing, map[string]any{"contents": script, "isActive": true}); err != nil {
			return err
		}
		use = "'" + ForwardScript + "'"
	case script != "":
		if _, err := c.create(ctx, "x:SieveSystemScript", map[string]any{"name": ForwardScript, "description": "Forwarded mail is sent as the forwarding address (set by the panel)", "isActive": true, "contents": script}); err != nil {
			return err
		}
		use = "'" + ForwardScript + "'"
	}
	if script != "" {
		// The server loads a new script before a stage may name it.
		if err := c.Action(ctx, "ReloadSettings"); err != nil {
			return err
		}
	}
	if err := c.update(ctx, "x:MtaStageRcpt", "singleton", map[string]any{"script": map[string]any{"match": map[string]any{}, "else": use}}); err != nil {
		return err
	}
	if script == "" && existing != "" {
		if err := c.destroy(ctx, "x:SieveSystemScript", existing); err != nil {
			return err
		}
	}
	return c.Action(ctx, "ReloadSettings")
}

// ---- Sending limits

// sendLimit names the rate limit the panel makes.
const sendLimit = "dokyr sending limit"

// SetSendLimit lets the signed-in senders of each of the server's domains submit
// perHour messages an hour, together per domain (0: no limit). Past it the server
// answers "try again later" (452). Mail coming in from outside is not counted.
func (c *Client) SetSendLimit(ctx context.Context, perHour int) error {
	var rules []struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	}
	if err := c.get(ctx, "x:MtaInboundThrottle", nil, []string{"description"}, &rules); err != nil {
		return err
	}
	var old []string
	for _, r := range rules {
		if r.Description == sendLimit {
			old = append(old, r.ID)
		}
	}
	if len(old) > 0 {
		if err := c.destroy(ctx, "x:MtaInboundThrottle", old...); err != nil {
			return err
		}
	}
	if perHour > 0 {
		// A limit is counted per value of its key: one count per sending domain.
		if _, err := c.create(ctx, "x:MtaInboundThrottle", map[string]any{
			"description": sendLimit, "enable": true, "key": map[string]any{"senderDomain": true},
			"match": map[string]any{"match": map[string]any{}, "else": "!is_empty(authenticated_as) && is_local_domain(sender_domain)"},
			"rate":  map[string]any{"count": perHour, "period": 3600000},
		}); err != nil {
			return err
		}
	}
	return c.Action(ctx, "ReloadSettings")
}
