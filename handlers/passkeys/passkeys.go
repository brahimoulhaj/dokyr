package passkeys

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	laravelauth "go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/internal/brand"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
	"app/teams"
)

const (
	ceremonyTTL   = 5 * time.Minute
	hostUnlockTTL = 15 * time.Minute
	confirmTTL    = 2 * time.Minute

	sessionHostUnlock = "passkeys.host_unlocked_until"
	sessionConfirm    = "passkeys.confirmed_until"
)

// passkeyMu serialises signature-counter verification and persistence.
var passkeyMu sync.Mutex

type ceremony struct {
	Kind    string               `json:"kind"`
	Origin  string               `json:"origin"`
	UserID  string               `json:"user_id,omitempty"`
	Session webauthn.SessionData `json:"session"`
	Expires time.Time            `json:"expires"`
}

func ceremonyKey(kind string) string {
	return "passkeys.ceremony." + kind
}

// HostUnlocked reports whether this browser session recently unlocked host access.
func HostUnlocked(r *web.Request) bool {
	until, ok := r.Session().Value[time.Time](sessionHostUnlock)

	return ok && date.Now(r).Before(until)
}

// GrantHostUnlock marks this browser session as unlocked for host access.
func GrantHostUnlock(r *web.Request) {
	r.Session().Put(sessionHostUnlock, date.Now(r).Add(hostUnlockTTL))
}

// HasPasskey reports whether the signed-in user has a passkey for this request's origin.
func HasPasskey(r *web.Request) (bool, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return false, nil
	}
	origin, err := authflow.Origin(r)
	if err != nil {
		return false, nil
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false, nil
	}
	keys, err := services.Store(r).Passkeys(r, user.ID, u.Hostname())
	if err != nil {
		return false, err
	}

	return len(keys) > 0, nil
}

// TakeConfirmation spends a one-time passkey confirmation for a destructive action.
func TakeConfirmation(r *web.Request) bool {
	until, ok := r.Session().Pull[time.Time](sessionConfirm)

	return ok && date.Now(r).Before(until)
}

func BeginLogin(r *web.Request) *web.Response {
	origin, err := authflow.Origin(r)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusUnprocessableEntity)
	}
	rp, err := relyingParty(origin)
	if err != nil {
		return web.Fail(err)
	}

	options, session, err := rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Put(ceremonyKey("login"), ceremony{
		Kind:    "login",
		Origin:  origin,
		Session: *session,
		Expires: date.Now(r).Add(ceremonyTTL),
	})

	return web.JSON(options).WithHeader("Cache-Control", "no-store")
}

func FinishLogin(r *web.Request) *web.Response {
	flow, ok := takeCeremony(r, "login")
	if !ok {
		return web.JSON(map[string]string{"message": "sign-in request expired; try again"}).WithStatus(http.StatusBadRequest)
	}

	passkeyMu.Lock()
	defer passkeyMu.Unlock()

	rp, err := relyingParty(flow.Origin)
	if err != nil {
		return web.Fail(err)
	}

	st := services.Store(r)
	found, cred, err := rp.FinishPasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := st.GetUserByID(r, string(userHandle))
		if err != nil {
			return nil, err
		}
		p, err := loadUser(r, u, rp.Config.RPID)
		if err != nil {
			return nil, err
		}
		for _, c := range p.Credentials {
			if bytes.Equal(c.ID, rawID) {
				return p, nil
			}
		}

		return nil, store.ErrNotFound
	}, flow.Session, r.Request)
	if err != nil || cred.Authenticator.CloneWarning {
		return web.JSON(map[string]string{"message": "could not verify this passkey; use your password or try another passkey"}).WithStatus(http.StatusUnauthorized)
	}

	u := found.(webauthnUser).User
	data, err := json.Marshal(cred)
	if err != nil {
		return web.Fail(err)
	}
	if err := st.UsePasskey(r, u.ID, rp.Config.RPID, base64.RawURLEncoding.EncodeToString(cred.ID), data); err != nil {
		return web.JSON(map[string]string{"message": "this passkey is no longer registered"}).WithStatus(http.StatusUnauthorized)
	}

	user, err := model.Find[models.User](r, u.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := laravelauth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]string{"redirect": "/"})
}

func BeginHostUnlock(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	return beginConfirmation(r, "host-unlock")
}

func FinishHostUnlock(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}
	if res := finishConfirmation(r, "host-unlock"); res != nil {
		return res
	}
	r.Session().Put(sessionHostUnlock, date.Now(r).Add(hostUnlockTTL))

	return web.NoContent()
}

func BeginConfirm(r *web.Request) *web.Response {
	return beginConfirmation(r, "confirm")
}

func FinishConfirm(r *web.Request) *web.Response {
	if res := finishConfirmation(r, "confirm"); res != nil {
		return res
	}
	r.Session().Put(sessionConfirm, date.Now(r).Add(confirmTTL))

	return web.NoContent()
}

func beginConfirmation(r *web.Request, kind string) *web.Response {
	origin, err := authflow.Origin(r)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusUnprocessableEntity)
	}
	rp, err := relyingParty(origin)
	if err != nil {
		return web.Fail(err)
	}

	current := models.CurrentUser(r)
	u, err := loadUser(r, store.User{ID: current.ID, Email: current.Email}, rp.Config.RPID)
	if err != nil {
		return web.Fail(err)
	}
	if len(u.Credentials) == 0 {
		return web.JSON(map[string]string{"message": "no passkey is registered for this account; confirm with your password"}).WithStatus(http.StatusUnprocessableEntity)
	}

	options, session, err := rp.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Put(ceremonyKey(kind), ceremony{
		Kind:    kind,
		Origin:  origin,
		UserID:  u.ID,
		Session: *session,
		Expires: date.Now(r).Add(ceremonyTTL),
	})

	return web.JSON(options).WithHeader("Cache-Control", "no-store")
}

func finishConfirmation(r *web.Request, kind string) *web.Response {
	flow, ok := takeCeremony(r, kind)
	if !ok {
		return web.JSON(map[string]string{"message": "sign-in request expired; try again"}).WithStatus(http.StatusBadRequest)
	}

	current := models.CurrentUser(r)
	if flow.UserID == "" || flow.UserID != current.ID {
		return web.JSON(map[string]string{"message": "sign-in session changed; try again"}).WithStatus(http.StatusBadRequest)
	}

	passkeyMu.Lock()
	defer passkeyMu.Unlock()

	rp, err := relyingParty(flow.Origin)
	if err != nil {
		return web.Fail(err)
	}
	u, err := loadUser(r, store.User{ID: current.ID, Email: current.Email}, rp.Config.RPID)
	if err != nil {
		return web.Fail(err)
	}

	cred, err := rp.FinishLogin(u, flow.Session, r.Request)
	if err != nil || cred.Authenticator.CloneWarning {
		return web.JSON(map[string]string{"message": "could not verify this passkey; use your password or try another passkey"}).WithStatus(http.StatusUnauthorized)
	}

	data, err := json.Marshal(cred)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.Store(r).UsePasskey(r, u.ID, rp.Config.RPID, base64.RawURLEncoding.EncodeToString(cred.ID), data); err != nil {
		return web.JSON(map[string]string{"message": "this passkey is no longer registered"}).WithStatus(http.StatusUnauthorized)
	}

	return nil
}

func takeCeremony(r *web.Request, kind string) (ceremony, bool) {
	flow, ok := r.Session().Pull[ceremony](ceremonyKey(kind))
	if !ok || flow.Kind != kind || date.Now(r).After(flow.Expires) {
		return ceremony{}, false
	}
	origin, err := authflow.Origin(r)
	if err != nil || flow.Origin != origin {
		return ceremony{}, false
	}

	return flow, true
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)

	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

type webauthnUser struct {
	store.User
	Credentials []webauthn.Credential
}

func (u webauthnUser) WebAuthnID() []byte                         { return []byte(u.ID) }
func (u webauthnUser) WebAuthnName() string                       { return u.Email }
func (u webauthnUser) WebAuthnDisplayName() string                { return u.Email }
func (u webauthnUser) WebAuthnCredentials() []webauthn.Credential { return u.Credentials }

func loadUser(ctx context.Context, u store.User, rpID string) (webauthnUser, error) {
	keys, err := services.Store(ctx).Passkeys(ctx, u.ID, rpID)
	if err != nil {
		return webauthnUser{}, err
	}
	out := webauthnUser{User: u}
	for _, key := range keys {
		var cred webauthn.Credential
		if err := json.Unmarshal(key.Credential, &cred); err != nil {
			return out, err
		}
		out.Credentials = append(out.Credentials, cred)
	}

	return out, nil
}

func relyingParty(origin string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}

	return webauthn.New(&webauthn.Config{
		RPDisplayName: brand.Name,
		RPID:          u.Hostname(),
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
	})
}
