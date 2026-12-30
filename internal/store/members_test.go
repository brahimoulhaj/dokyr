package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// TestMemberAccessMigration: the oldest owner of each organisation becomes its original
// one, everybody keeps every project, and running the server follows the ownership of the
// default organisation instead of staying with the first account.
func TestMemberAccessMigration(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "old.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.migrate(ctx, 77); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO organizations (id, name, slug, created_at, updated_at) VALUES ('other', 'Other', 'other', 'now', 'now')`,
		// u1 set the panel up, handed it to u2 and was removed; u3 is an owner made from the
		// command line, u4 a maintainer.
		`INSERT INTO users (id, email, password_hash, role, platform_admin, created_at, updated_at) VALUES
			('u1', 'gone@example.com', 'h', 'owner', 1, 'now', 'now'), ('u2', 'two@example.com', 'h', 'admin', 0, 'now', 'now'),
			('u3', 'three@example.com', 'h', 'owner', 0, 'now', 'now'), ('u4', 'four@example.com', 'h', 'maintainer', 0, 'now', 'now')`,
		`INSERT INTO org_members (org_id, user_id, role, created_at, updated_at) VALUES
			('` + DefaultOrgID + `', 'u2', 'owner', 'now', 'now'), ('` + DefaultOrgID + `', 'u3', 'owner', 'now', 'now'),
			('` + DefaultOrgID + `', 'u4', 'maintainer', 'now', 'now'), ('other', 'u4', 'owner', 'now', 'now')`,
		`INSERT INTO user_invites (id, org_id, email, role, token_hash, expires_at, created_at, updated_at)
			VALUES ('i1', '` + DefaultOrgID + `', 'new@example.com', 'admin', 'th', '2999-01-01T00:00:00Z', 'now', 'now')`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUserByID(ctx, "u1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the removed former owner is still there: %v", err)
	}
	for id, want := range map[string]User{
		"u2": {Role: "owner", OriginalOwner: true, PlatformAdmin: true},
		"u3": {Role: "owner", PlatformAdmin: true},
		"u4": {Role: "maintainer"},
	} {
		u, err := s.GetUserByID(ctx, id)
		if err != nil || u.Role != want.Role || u.OriginalOwner != want.OriginalOwner || u.PlatformAdmin != want.PlatformAdmin || !u.AllProjects {
			t.Errorf("%s = %+v, %v", id, u, err)
		}
	}
	if u, err := s.FirstOwner(WithOrg(ctx, "other")); err != nil || u.ID != "u4" {
		t.Errorf("original owner of the other organisation = %+v, %v", u, err)
	}
	if inv, err := s.InviteByToken(ctx, "th"); err != nil || !inv.Access.All {
		t.Errorf("invite = %+v, %v", inv, err)
	}
}

// TestProjectLimit: a context limited to one project lists what is in it only, sees by ID
// only that, and WithOrg lifts the limit.
func TestProjectLimit(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	type side struct{ project, app, database, route, redirect string }
	make := func(name string) side {
		t.Helper()
		p, err := s.CreateProject(ctx, name, "")
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.CreateApp(ctx, p.ID, AppInput{Name: name + "-web", Image: "nginx:1", Port: 80, Mounts: []AppMount{{Type: "volume", Source: name + "-data", Target: "/data"}}})
		if err != nil {
			t.Fatal(err)
		}
		net := name + "-net"
		d, err := s.CreateDBInstance(ctx, DBInstance{ProjectID: p.ID, Name: name + "-db", Engine: "postgres", Version: "17", VPC: &net}, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.CreateRoute(ctx, RouteInput{Hostname: name + ".example.com", Path: "/", AppID: a.ID, TLSMode: TLSAuto})
		if err != nil {
			t.Fatal(err)
		}
		x, err := s.CreateRedirect(ctx, "www."+name+".example.com", name+".example.com", TLSAuto)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range []Event{{Action: "app.deploy", TargetType: "app", TargetID: a.ID}, {Action: "user.invite", TargetType: "user", TargetID: "x"}} {
			if err := s.AddEvent(WithOrg(ctx, DefaultOrgID), e); err != nil {
				t.Fatal(err)
			}
		}
		return side{p.ID, a.ID, d.ID, r.ID, x.ID}
	}
	mine, theirs := make("mine"), make("theirs")
	org := WithOrg(ctx, DefaultOrgID)
	limited := WithProjects(org, []string{mine.project})

	counts := func(ctx context.Context) map[string]int {
		t.Helper()
		out := map[string]int{}
		add := func(what string, n int, err error) {
			t.Helper()
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			out[what] = n
		}
		projects, err := s.ListProjects(ctx)
		add("projects", len(projects), err)
		dbs, err := s.ListDBInstances(ctx)
		add("databases", len(dbs), err)
		routes, err := s.AllRoutes(ctx)
		add("routes", len(routes), err)
		redirects, err := s.ListRedirects(ctx)
		add("redirects", len(redirects), err)
		vpcs, err := s.VPCs(ctx)
		add("networks", len(vpcs), err)
		found, _, err := s.SearchResources(ctx, "")
		add("search", len(found), err)
		events, err := s.ListEvents(ctx, 50)
		add("events", len(events), err)
		_, total, err := s.SearchEvents(ctx, EventQuery{Limit: 50})
		add("event search", total, err)
		volumes, err := s.VolumeBackupStates(ctx, func(a App) []string { return []string{a.Mounts[0].Source} })
		add("volumes", len(volumes), err)
		backups, err := s.DatabaseBackupStates(ctx)
		add("database backups", len(backups), err)
		return out
	}
	want := map[string][3]int{ // everything, limited to one project, limited to none
		"projects": {2, 1, 0}, "databases": {2, 1, 0}, "routes": {2, 1, 0}, "redirects": {2, 1, 0}, "networks": {2, 1, 0},
		"search": {8, 4, 0}, "events": {4, 1, 0}, "event search": {4, 1, 0}, "volumes": {2, 1, 0}, "database backups": {2, 1, 0},
	}
	for i, c := range []context.Context{org, limited, WithProjects(org, nil)} {
		got := counts(c)
		for what, n := range want {
			if got[what] != n[i] {
				t.Errorf("context %d: %d %s, want %d", i, got[what], what, n[i])
			}
		}
	}
	if got := counts(WithOrg(limited, DefaultOrgID)); got["projects"] != 2 {
		t.Errorf("WithOrg keeps the limit: %v", got)
	}

	for kind, ids := range map[string][2]string{
		KindProject: {mine.project, theirs.project}, KindApp: {mine.app, theirs.app}, KindDatabase: {mine.database, theirs.database},
		KindRoute: {mine.route, theirs.route}, KindRedirect: {mine.redirect, theirs.redirect},
		KindHost: {"mine.example.com", "theirs.example.com"},
	} {
		if err := s.InOrg(limited, kind, ids[0]); err != nil {
			t.Errorf("%s of a visible project: %v", kind, err)
		}
		if err := s.InOrg(limited, kind, ids[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a hidden project: %v", kind, err)
		}
	}
	// A hostname shared with a hidden project is not theirs to change.
	if _, err := s.CreateRoute(ctx, RouteInput{Hostname: "mine.example.com", Path: "/api", AppID: theirs.app, TLSMode: TLSAuto}); err != nil {
		t.Fatal(err)
	}
	if err := s.InOrg(limited, KindHost, "mine.example.com"); !errors.Is(err, ErrNotFound) {
		t.Errorf("shared hostname: %v", err)
	}

	for name, want := range map[string]bool{"mine-net": false, "theirs-net": true, "new-net": false} {
		if got, err := s.VPCHidden(limited, name); err != nil || got != want {
			t.Errorf("VPCHidden(%s) = %v, %v", name, got, err)
		}
	}
	for volume, want := range map[string]bool{"mine-data": false, "theirs-data": true, "new": false} {
		if got, err := s.VolumeHidden(limited, volume); err != nil || got != want {
			t.Errorf("VolumeHidden(%s) = %v, %v", volume, got, err)
		}
	}

	// The proxy's configuration holds every redirect, whoever's request rebuilds it.
	for _, c := range []context.Context{limited, WithOrg(ctx, "another")} {
		sites, err := s.ProxySites(c)
		if err != nil || len(sites) != 4 {
			t.Errorf("proxy sites = %d, %v; want 4", len(sites), err)
		}
	}

	// A deleted project takes the member's access to it along, and leaves them with none.
	u, err := s.CreateMember(org, "m@example.com", "h", "viewer", ProjectAccess{IDs: []string{mine.project, "gone"}})
	if err != nil || u.AllProjects || len(u.ProjectIDs) != 1 {
		t.Fatalf("member = %+v, %v", u, err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM member_projects WHERE project_id = ?`, mine.project); err != nil {
		t.Fatal(err)
	}
	if u, err = s.GetUserByID(org, u.ID); err != nil || u.AllProjects || len(u.ProjectIDs) != 0 {
		t.Fatalf("member after = %+v, %v", u, err)
	}
}
