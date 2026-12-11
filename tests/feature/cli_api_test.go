package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"

	"app/database/factories"
	panelauth "app/internal/auth"
	"app/internal/store"
	"app/services"
	"app/tests"
)

func TestCLIApiMetaAndBearerAuth(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User.State(factories.Admin))
	maintainer := client.Create(factories.User.State(factories.Maintainer))

	res := client.GetJSON("/api/meta").AssertOK()
	var meta struct {
		APIVersion int `json:"api_version"`
	}
	if err := json.Unmarshal([]byte(res.Body), &meta); err != nil || meta.APIVersion != 1 {
		t.Fatalf("unexpected /api/meta: %s (%v)", res.Body, err)
	}

	// Unauthenticated API requests receive 401.
	client.GetJSON("/api/auth/me").AssertUnauthorized()
	client.WithHeader("Authorization", "Bearer dokyr_invalid").GetJSON("/api/auth/me").AssertUnauthorized()

	st := services.Store(client.Context())
	adminSecret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), admin.ID, "admin-cli", panelauth.HashToken(adminSecret)); err != nil {
		t.Fatal(err)
	}
	maintSecret := "dokyr_" + panelauth.NewToken()
	if _, err := st.CreateAPIToken(client.Context(), maintainer.ID, "maint-cli", panelauth.HashToken(maintSecret)); err != nil {
		t.Fatal(err)
	}

	// Valid bearer token authenticates and scopes to the token's org.
	meRes := client.WithHeader("Authorization", "Bearer "+adminSecret).GetJSON("/api/auth/me").AssertOK()
	var me struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.Unmarshal([]byte(meRes.Body), &me); err != nil || me.Email != admin.Email || me.Role != "admin" {
		t.Fatalf("unexpected /api/auth/me: %s (%v)", meRes.Body, err)
	}

	// Create a project and app via the CLI JSON API.
	projRes := client.WithHeader("Authorization", "Bearer "+adminSecret).PostJSON("/api/projects", map[string]any{
		"name": "cli-proj",
	}).AssertCreated()
	var proj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(projRes.Body), &proj); err != nil || proj.ID == "" {
		t.Fatalf("unexpected project response: %s", projRes.Body)
	}

	appRes := client.WithHeader("Authorization", "Bearer "+adminSecret).PostJSON("/api/projects/"+proj.ID+"/apps", map[string]any{
		"name":  "worker",
		"image": "nginx:alpine",
		"port":  80,
	}).AssertCreated()
	var app struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(appRes.Body), &app); err != nil || app.ID == "" {
		t.Fatalf("unexpected app response: %s", appRes.Body)
	}

	// Maintainer token cannot DELETE apps.
	client.WithHeader("Authorization", "Bearer "+maintSecret).Delete("/api/apps/" + app.ID).AssertForbidden()

	// Admin token can DELETE apps.
	client.WithHeader("Authorization", "Bearer "+adminSecret).Delete("/api/apps/" + app.ID).AssertNoContent()
}

func TestCLIApiTokenExchangeAndLogout(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	logIn(client, user.Email)

	verifier := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGH"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	approveRes := client.PostJSON("/cli/authorize", map[string]any{
		"port":      54321,
		"state":     "0123456789abcdef0123456789abcdef",
		"challenge": challenge,
		"device":    "macbook",
	}).AssertOK()

	var approved struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(approveRes.Body), &approved); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(approved.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	code := parsed.Query().Get("code")

	tokRes := client.PostJSON("/api/cli/token", map[string]any{
		"code":     code,
		"verifier": verifier,
	}).AssertOK()
	var granted struct {
		Token string `json:"token"`
		Email string `json:"email"`
		OrgID string `json:"org_id"`
	}
	if err := json.Unmarshal([]byte(tokRes.Body), &granted); err != nil || granted.Token == "" || granted.OrgID != store.DefaultOrgID {
		t.Fatalf("unexpected /api/cli/token: %s (%v)", tokRes.Body, err)
	}

	// Token works on /api/auth/me, then /api/cli/logout revokes it.
	client.WithHeader("Authorization", "Bearer "+granted.Token).GetJSON("/api/auth/me").AssertOK()
	client.WithHeader("Authorization", "Bearer "+granted.Token).PostJSON("/api/cli/logout", nil).AssertNoContent()
	client.WithHeader("Authorization", "Bearer "+granted.Token).GetJSON("/api/auth/me").AssertUnauthorized()
}
