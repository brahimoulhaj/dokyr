package mcpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/internal/account"
	"app/internal/deploy"
	"app/internal/executor/executortest"
	"app/internal/store"
)

// env is one signed-in person. A request goes where the web app would send it: to a
// browser action when there is one, otherwise to the API.
type env struct {
	t        *testing.T
	srv      *Server
	ex       *executortest.Fake
	deployer *deploy.Service
	user     *store.User
	org      string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st := openStore(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ex := executortest.New()
	deployer := deploy.New(context.Background(), deploy.Options{
		Store: st, Executor: ex, DataDir: t.TempDir(), Log: log, StartGrace: 10 * time.Millisecond, MaxDrain: time.Millisecond,
		// New apps get a TCP health check: every fake container accepts the connection.
		Dial: func(context.Context, string, string) (net.Conn, error) {
			c1, c2 := net.Pipe()
			c2.Close()
			return c1, nil
		},
	})
	srv := New(st, account.New(st), log, "test")
	srv.SetDeployer(deployer)
	return &env{t: t, srv: srv, ex: ex, deployer: deployer, org: store.DefaultOrgID}
}

// signIn creates the server's owner: the first user, and so a platform admin.
func (e *env) signIn() {
	e.t.Helper()
	u, err := e.srv.store.CreateUser(store.WithOrg(e.t.Context(), e.org), "owner@example.test", "", account.RoleOwner)
	if err != nil {
		e.t.Fatal(err)
	}
	e.user = &u
}

// join is another person with a role in the same team.
func (e *env) join(email, role string) *env {
	e.t.Helper()
	u, err := e.srv.store.CreateUser(store.WithOrg(e.t.Context(), e.org), email, "", role)
	if err != nil {
		e.t.Fatal(err)
	}
	member := *e
	member.user = &u
	return &member
}

func (e *env) newOrg(name string) *env {
	e.t.Helper()
	org, err := e.srv.store.CreateOrganization(e.t.Context(), name, name, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	other := *e
	other.org = org.ID
	return &other
}

func (e *env) request(method, path string, body any) *http.Request {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	return httptest.NewRequest(method, path, r)
}

func (e *env) raw(method, path string, body any) (int, []byte) {
	e.t.Helper()
	req, rec := e.request(method, path, body), httptest.NewRecorder()
	browser := http.NewServeMux()
	patterns := []string{"PUT /api/settings/panel"}
	for pattern := range e.srv.resourceActions() {
		patterns = append(patterns, pattern)
	}
	for _, pattern := range patterns {
		browser.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if e.user == nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			ctx := store.WithOrg(r.Context(), e.org)
			e.srv.BrowserSettings(pattern, *e.user, "session")(w, r.WithContext(ctx))
		})
	}
	if _, pattern := browser.Handler(req); pattern != "" {
		browser.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	return e.token(method, path, body)
}

// token sends the request as an API token of the same person.
func (e *env) token(method, path string, body any) (int, []byte) {
	e.t.Helper()
	req, rec := e.request(method, path, body), httptest.NewRecorder()
	if e.user != nil {
		p := &principal{user: *e.user, token: &store.APIToken{ID: "test", OrgID: e.org, UserID: e.user.ID, Name: "test"}}
		req = req.WithContext(context.WithValue(req.Context(), principalKey, p))
	}
	e.srv.routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (e *env) call(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	code, b := e.raw(method, path, body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return code, out
}

// must sends a request and fails the test unless the status matches.
func (e *env) must(want int, method, path string, body any) map[string]any {
	e.t.Helper()
	code, out := e.call(method, path, body)
	if code != want {
		e.t.Fatalf("%s %s = %d %v, want %d", method, path, code, out, want)
	}
	return out
}

func (e *env) list(path string) []map[string]any {
	e.t.Helper()
	code, b := e.raw("GET", path, nil)
	var out []map[string]any
	if err := json.Unmarshal(b, &out); code != 200 || err != nil {
		e.t.Fatalf("GET %s = %d %s (%v)", path, code, b, err)
	}
	return out
}

type fakeProxy struct{}

func (*fakeProxy) Apply(context.Context) error { return nil }
