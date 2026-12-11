package cliauth

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/auth"
	"app/models"
	"app/teams"
)

const (
	grantTTL  = 5 * time.Minute
	grantsMax = 1000
	deviceMax = 48
)

var (
	challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	stateRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// Grant is an approved CLI login waiting for POST /api/cli/token to exchange it.
type Grant struct {
	UserID    string
	OrgID     string
	Challenge string
	Device    string
	Expires   time.Time
}

var (
	grantsMu sync.Mutex
	grants   = map[string]Grant{}
)

func addGrant(now time.Time, codeHash string, grant Grant) bool {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	for k, v := range grants {
		if now.After(v.Expires) {
			delete(grants, k)
		}
	}
	if len(grants) >= grantsMax {
		return false
	}
	grants[codeHash] = grant

	return true
}

// TakeGrant removes and returns a pending CLI grant; each code works at most once.
func TakeGrant(now time.Time, code string) (Grant, bool) {
	hash := auth.HashToken(code)
	grantsMu.Lock()
	defer grantsMu.Unlock()
	grant, ok := grants[hash]
	delete(grants, hash)

	return grant, ok && now.Before(grant.Expires)
}

type Query struct {
	Port      int    `json:"port"`
	State     string `json:"state"`
	Challenge string `json:"challenge"`
	Device    string `json:"device"`
	Code      string `json:"code"`
}

type ApproveInput struct {
	Port      int    `json:"port"`
	State     string `json:"state"`
	Challenge string `json:"challenge"`
	Device    string `json:"device"`
}

func Show(r *web.Request) *web.Response {
	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("auth/CliAuthorize", inertia.Props{
		"valid":     validRequest(q.Port, q.State, q.Challenge),
		"port":      q.Port,
		"state":     q.State,
		"challenge": q.Challenge,
		"device":    q.Device,
		"code":      q.Code,
	})
}

func Store(r *web.Request) *web.Response {
	in, err := r.Bind[ApproveInput]()
	if err != nil {
		return web.Fail(err)
	}
	if !validRequest(in.Port, in.State, in.Challenge) {
		return web.JSON(map[string]string{
			"message": "this sign-in request is not valid; run the login command again",
		}).WithStatus(http.StatusUnprocessableEntity)
	}

	user := models.CurrentUser(r)
	team := teams.FromContext(r)
	now := date.Now(r)
	code := auth.NewToken()
	grant := Grant{
		UserID:    user.ID,
		OrgID:     team.ID,
		Challenge: in.Challenge,
		Device:    cleanDevice(in.Device),
		Expires:   now.Add(grantTTL),
	}
	if !addGrant(now, auth.HashToken(code), grant) {
		return web.JSON(map[string]string{
			"message": "too many attempts, try again later",
		}).WithStatus(http.StatusTooManyRequests)
	}

	redirect := url.URL{
		Scheme:   "http",
		Host:     "127.0.0.1:" + strconv.Itoa(in.Port),
		Path:     "/callback",
		RawQuery: url.Values{"code": {code}, "state": {in.State}}.Encode(),
	}

	return web.JSON(map[string]string{"redirect": redirect.String()})
}

func validRequest(port int, state, challenge string) bool {
	return port >= 1024 && port <= 65535 && stateRe.MatchString(state) && challengeRe.MatchString(challenge)
}

func cleanDevice(raw string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return -1
		}

		return r
	}, raw))
	if utf8.RuneCountInString(name) > deviceMax {
		name = string([]rune(name)[:deviceMax])
	}
	if name == "" {
		return "unknown device"
	}

	return name
}
