package api

import (
	"context"
	"testing"
)

func TestProjectFavorites(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	shop := e.must(201, "POST", "/api/projects", map[string]any{"name": "Shop"})["id"].(string)
	blog := e.must(201, "POST", "/api/projects", map[string]any{"name": "Blog"})["id"].(string)
	favorites := func() map[string]bool {
		t.Helper()
		out := map[string]bool{}
		for _, raw := range e.list("/api/projects") {
			out[raw["id"].(string)] = raw["favorite"].(bool)
		}
		return out
	}
	e.must(204, "PUT", "/api/projects/"+shop+"/favorite", nil)
	e.must(204, "PUT", "/api/projects/"+shop+"/favorite", nil) // again changes nothing
	if got := favorites(); !got[shop] || got[blog] {
		t.Fatalf("favorites = %v", got)
	}
	// They are one user's own.
	other, err := e.srv.store.CreateUser(context.Background(), "other@example.test", "x", "maintainer")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.srv.store.ProjectFavorites(context.Background(), other.ID); err != nil || len(got) != 0 {
		t.Fatalf("another user's favorites = %v, %v", got, err)
	}
	e.must(204, "DELETE", "/api/projects/"+shop+"/favorite", nil)
	if favorites()[shop] {
		t.Fatal("still a favorite")
	}
	e.must(404, "PUT", "/api/projects/none/favorite", nil)
	// A deleted project leaves nothing behind.
	e.must(204, "PUT", "/api/projects/"+blog+"/favorite", nil)
	e.must(204, "DELETE", "/api/projects/"+blog, nil)
	favorites()
}
