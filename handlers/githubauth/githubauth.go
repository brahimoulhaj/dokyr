package githubauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	laravelauth "go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/support/authflow"
)

const (
	CallbackPath = "/api/auth/github/callback"

	flowTTL    = 5 * time.Minute
	sessionKey = "github.login_flow"
)

// HTTPClient is used for GitHub OAuth token exchange and identity lookup; tests swap it
// to avoid hitting the network.
var HTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type loginFlow struct {
	State    string    `json:"state"`
	Origin   string    `json:"origin"`
	Verifier string    `json:"verifier"`
	ClientID string    `json:"client_id"`
	UserID   string    `json:"user_id,omitempty"`
	Expires  time.Time `json:"expires"`
}

type StartInput struct {
	Link     bool   `json:"link"`
	Password string `json:"password"`
}

type CallbackQuery struct {
	State string `json:"state"`
	Code  string `json:"code"`
	Error string `json:"error"`
}

func Methods(r *web.Request) *web.Response {
	origin, originErr := authflow.Origin(r)
	cfg, err := services.Store(r).GitHubLoginConfig(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"passkeys": originErr == nil,
		"github":   originErr == nil && cfg.ClientID != "" && cfg.ClientSecret != "",
		"origin":   origin,
	}).WithHeader("Cache-Control", "no-store")
}

func Start(r *web.Request) *web.Response {
	in, err := r.Bind[StartInput]()
	if err != nil {
		return web.Fail(err)
	}

	var userID string
	if in.Link {
		user := models.CurrentUser(r)
		if user == nil {
			return web.Abort(http.StatusUnauthorized)
		}
		ok, err := auth.VerifyPassword(user.PasswordHash, in.Password)
		if err != nil || !ok {
			return web.JSON(map[string]string{"message": "the current password is incorrect"}).WithStatus(http.StatusUnauthorized)
		}
		userID = user.ID
	}

	origin, err := authflow.Origin(r)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusUnprocessableEntity)
	}
	cfg, err := services.Store(r).GitHubLoginConfig(r)
	if err != nil {
		return web.Fail(err)
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		if in.Link && canSetup(r) {
			return startSetup(r, origin, userID)
		}
		return web.JSON(map[string]string{"message": "GitHub sign-in is not configured"}).WithStatus(http.StatusUnprocessableEntity)
	}

	return web.JSON(map[string]string{"url": authorizeURL(r, origin, userID, cfg)}).WithHeader("Cache-Control", "no-store")
}
func authorizeURL(r *web.Request, origin, userID string, cfg store.GitHubLoginConfig) string {
	state := auth.NewToken()
	verifier := auth.NewToken()
	r.Session().Put(sessionKey, loginFlow{
		State:    state,
		Origin:   origin,
		Verifier: verifier,
		ClientID: cfg.ClientID,
		UserID:   userID,
		Expires:  date.Now(r).Add(flowTTL),
	})

	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {origin + CallbackPath},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}

	return "https://github.com/login/oauth/authorize?" + q.Encode()

}

func Callback(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	failTarget := "/login?auth_error=github"
	if current != nil {
		failTarget = "/settings?tab=security&auth_error=github"
	}
	fail := func() *web.Response {
		return web.Redirect(failTarget).WithStatus(http.StatusSeeOther).WithHeader("Cache-Control", "no-store")
	}

	query, err := r.Query[CallbackQuery]()
	if err != nil || query.State == "" || query.Error != "" || query.Code == "" {
		return fail()
	}

	flow, ok := r.Session().Pull[loginFlow](sessionKey)
	origin, originErr := authflow.Origin(r)
	if !ok || flow.State != query.State || date.Now(r).After(flow.Expires) || originErr != nil || flow.Origin != origin {
		return fail()
	}
	if flow.UserID != "" && (current == nil || current.ID != flow.UserID) {
		return fail()
	}

	cfg, err := services.Store(r).GitHubLoginConfig(r)
	if err != nil || cfg.ClientID != flow.ClientID || cfg.ClientSecret == "" {
		return fail()
	}

	ctx, cancel := context.WithTimeout(r, 15*time.Second)
	defer cancel()
	subject, login, err := exchangeIdentity(ctx, cfg, flow, query.Code)
	if err != nil {
		slog.WarnContext(r, "GitHub sign-in failed", "error", err)

		return fail()
	}

	if flow.UserID != "" {
		if err := services.Store(r).LinkGitHub(r, flow.UserID, subject, login); err != nil {
			return fail()
		}

		return web.Redirect("/settings?tab=security").WithStatus(http.StatusSeeOther).WithHeader("Cache-Control", "no-store")
	}

	u, err := services.Store(r).GitHubUser(r, subject)
	if err != nil {
		return fail()
	}
	user, err := model.Find[models.User](r, u.ID)
	if err != nil {
		return fail()
	}
	if err := laravelauth.Login(r, &user, false); err != nil {
		return fail()
	}

	return web.RedirectRoute("dashboard").WithStatus(http.StatusSeeOther).WithHeader("Cache-Control", "no-store")
}

func exchangeIdentity(ctx context.Context, cfg store.GitHubLoginConfig, flow loginFlow, code string) (string, string, error) {
	form := url.Values{
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {code},
		"redirect_uri":  {flow.Origin + CallbackPath},
		"code_verifier": {flow.Verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := HTTPClient.Do(req)
	if err != nil {
		return "", "", err
	}
	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&token)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || token.Error != "" || token.AccessToken == "" {
		return "", "", errors.New("GitHub token exchange failed")
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	res, err = HTTPClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()

	var identity struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&identity); err != nil || res.StatusCode != http.StatusOK || identity.ID <= 0 || identity.Login == "" {
		return "", "", fmt.Errorf("GitHub identity request failed")
	}

	return strconv.FormatInt(identity.ID, 10), identity.Login, nil
}
