package feature_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/webauthn"

	"app/database/factories"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/tests"
)

type syntheticPasskey struct {
	userID  string
	credID  []byte
	private *ecdsa.PrivateKey
	rpID    string
	counter byte
}

func registerSyntheticPasskey(t *testing.T, st *store.Store, user models.User, rpID string) *syntheticPasskey {
	t.Helper()

	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubCBOR, err := cbor.Marshal(map[int]any{
		1:  2,
		3:  -7,
		-1: 1,
		-2: private.X.FillBytes(make([]byte, 32)),
		-3: private.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}

	credID := []byte("cred-" + user.ID)
	cred := webauthn.Credential{
		ID:        credID,
		PublicKey: pubCBOR,
		Flags: webauthn.CredentialFlags{
			UserPresent:  true,
			UserVerified: true,
		},
	}
	data, err := json.Marshal(cred)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddPasskey(t.Context(), store.Passkey{
		UserID:       user.ID,
		RPID:         rpID,
		CredentialID: base64.RawURLEncoding.EncodeToString(credID),
		Name:         "Laptop",
		Credential:   data,
	}); err != nil {
		t.Fatal(err)
	}

	return &syntheticPasskey{
		userID:  user.ID,
		credID:  credID,
		private: private,
		rpID:    rpID,
	}
}

func (k *syntheticPasskey) assertion(t *testing.T, challenge, origin string, uv bool) map[string]any {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	k.counter++

	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatal(err)
	}

	flags := byte(0x05)
	if !uv {
		flags = 0x01
	}
	rpHash := sha256.Sum256([]byte(k.rpID))
	authData := append([]byte{}, rpHash[:]...)
	authData = append(authData, flags, 0, 0, 0, k.counter)

	clientHash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), clientHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, k.private, digest[:])
	if err != nil {
		t.Fatal(err)
	}

	return map[string]any{
		"id":    b64(k.credID),
		"rawId": b64(k.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData),
			"authenticatorData": b64(authData),
			"signature":         b64(sig),
			"userHandle":        b64([]byte(k.userID)),
		},
		"clientExtensionResults": map[string]any{},
	}
}

func challengeFrom(t *testing.T, body string) string {
	t.Helper()
	var payload struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode challenge: %v", err)
	}
	if payload.PublicKey.Challenge == "" {
		t.Fatalf("missing challenge in %s", body)
	}

	return payload.PublicKey.Challenge
}

func TestPasskeyLoginSignsInWithAValidAssertion(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	key := registerSyntheticPasskey(t, st, user, "example.com")

	client.Get("/login").AssertOK().AssertProp("passkeys", true)

	// Wrong origin and missing user verification are both rejected.
	for _, bad := range []struct {
		origin string
		uv     bool
	}{
		{"https://evil.example", true},
		{"https://example.com", false},
	} {
		begin := client.PostJSON("/auth/passkeys/login/begin", map[string]any{}).AssertOK()
		challenge := challengeFrom(t, begin.Body)
		client.PostJSON("/auth/passkeys/login/finish", key.assertion(t, challenge, bad.origin, bad.uv)).
			AssertStatus(http.StatusUnauthorized).
			AssertGuest()
	}

	// Valid assertion signs the user in.
	begin := client.PostJSON("/auth/passkeys/login/begin", map[string]any{}).AssertOK()
	challenge := challengeFrom(t, begin.Body)
	payload := key.assertion(t, challenge, "https://example.com", true)
	client.PostJSON("/auth/passkeys/login/finish", payload).
		AssertOK().
		AssertAuthenticatedAs(&user)

	// Replaying the consumed challenge fails.
	tests.New(t).PostJSON("/auth/passkeys/login/finish", payload).AssertStatus(http.StatusBadRequest)
}

func TestPasskeyHostUnlockRequiresAdminAndAValidAssertion(t *testing.T) {
	client := tests.New(t)
	st := services.Store(client.Context())
	if err := st.SetSetting(client.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}

	// Maintainers cannot unlock the host.
	maintainer := client.Create(factories.User.State(factories.Maintainer))
	logIn(client, maintainer.Email)
	client.PostJSON("/auth/passkeys/host-unlock/begin", map[string]any{}).AssertForbidden()

	// Admins without a passkey get 422.
	adminClient := tests.New(t)
	adminSt := services.Store(adminClient.Context())
	if err := adminSt.SetSetting(adminClient.Context(), store.SettingPanelDomain, "example.com"); err != nil {
		t.Fatal(err)
	}
	admin := adminClient.Create(factories.User.State(factories.Admin))
	logIn(adminClient, admin.Email)
	adminClient.PostJSON("/auth/passkeys/host-unlock/begin", map[string]any{}).AssertStatus(http.StatusUnprocessableEntity)

	// Admins with a passkey unlock host access and can confirm destructive actions.
	key := registerSyntheticPasskey(t, adminSt, admin, "example.com")
	begin := adminClient.PostJSON("/auth/passkeys/host-unlock/begin", map[string]any{}).AssertOK()
	challenge := challengeFrom(t, begin.Body)
	payload := key.assertion(t, challenge, "https://example.com", true)
	adminClient.PostJSON("/auth/passkeys/host-unlock/finish", payload).AssertNoContent()
	adminClient.PostJSON("/auth/passkeys/host-unlock/finish", payload).AssertStatus(http.StatusBadRequest)

	// Destructive-action confirmation works for any signed-in user with a passkey.
	cBegin := adminClient.PostJSON("/auth/passkeys/confirm/begin", map[string]any{}).AssertOK()
	cChallenge := challengeFrom(t, cBegin.Body)
	adminClient.PostJSON("/auth/passkeys/confirm/finish", key.assertion(t, cChallenge, "https://example.com", true)).AssertNoContent()
}
