package database

import (
	"errors"
	"strings"
	"testing"

	"panel/internal/store"
)

// Two databases an app could not tell apart in ${db.NAME.…} cannot be made, by any way
// that leads there. The same name where no app sees both stays allowed.
func TestDatabaseNamesStayUnambiguous(t *testing.T) {
	svc, _, p := sharedService(t)
	ctx := t.Context()
	project := func(name string) store.Project {
		t.Helper()
		out, err := svc.st.CreateProject(ctx, name, "")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	q, r := project("other"), project("third")
	taken := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrConflict) {
			t.Fatalf("%s: %v, want a conflict", what, err)
		}
	}

	// Create: one per VPC, whatever the project.
	first := createOn(t, svc, p, "main", ptr("web"))
	in := input(q, "postgres", "18")
	in.VPC = ptr("web")
	_, err := svc.Create(ctx, in)
	taken("create on the same VPC", err)

	// Isolated, or on another VPC, no app sees both.
	second := createOn(t, svc, q, "main", ptr(""))
	third := createOn(t, svc, r, "main", ptr("data"))

	// Share: one per team.
	setShared(t, svc, second, true)
	_, err = svc.SetShared(ctx, first.ID, true)
	taken("share a second one", err)
	if got, err := svc.st.GetDBInstance(ctx, first.ID); err != nil || got.Shared {
		t.Fatalf("shared anyway: %+v %v", got, err)
	}

	// Changing the VPC of a stopped one.
	if err := svc.Action(ctx, third.ID, "stop"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	_, err = svc.ConfigureStopped(ctx, third.ID, ptr("web"), nil)
	taken("move to the VPC", err)
	if svc.Runtime(ctx, third.ID) != "exited" {
		t.Fatal("a refused move removed the container")
	}
	if got, err := svc.st.GetDBInstance(ctx, third.ID); err != nil || *got.VPC != "data" {
		t.Fatalf("moved anyway: %+v %v", got, err)
	}
	if _, err := svc.ConfigureStopped(ctx, third.ID, ptr(""), nil); err != nil {
		t.Fatal(err)
	}

	// Moving to a project that has one.
	_, err = svc.MoveProject(ctx, third.ID, q.ID)
	taken("move to the project", err)

	// Another team's names are its own.
	owner, err := svc.st.CreateUser(ctx, "o@example.com", "hash", "owner")
	if err != nil {
		t.Fatal(err)
	}
	org, err := svc.st.CreateOrganization(ctx, "Second", "second", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	outside, err := svc.st.CreateProject(store.WithOrg(ctx, org.ID), "outside", "")
	if err != nil {
		t.Fatal(err)
	}
	setShared(t, svc, createOn(t, svc, outside, "main", ptr("web")), true)
}

// ${db.INSTANCE.DATABASE.FIELD} is another database of the instance, for its application
// user, who must have access to it.
func TestDatabaseReferencesNameADatabase(t *testing.T) {
	svc, _, p := testService(t)
	ctx := t.Context()
	d, err := svc.Create(ctx, input(p, "postgres", "18"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	resolve := func(value string) (string, error) {
		out, err := ResolveEnvironment(ctx, svc.st, p.ID, map[string]string{"X": value})
		return out["X"], err
	}
	means := func(value, want string) {
		t.Helper()
		if got, err := resolve(value); err != nil || got != want {
			t.Fatalf("%s = %q, %v; want %q", value, got, err, want)
		}
	}
	refused := func(value, why string) {
		t.Helper()
		if got, err := resolve(value); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%s = %q, %v; want an error with %q", value, got, err, why)
		}
	}
	creds, err := svc.st.DBInstanceCredentials(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	url := func(database string) string {
		other := d
		other.DatabaseName = database
		return Connection(other, creds)["URL"]
	}

	// The first one needs no catalog, by its name or without.
	means("${db.main.URL}", url("app"))
	means("${db.main.app.URL}", url("app"))
	refused("${db.main.shop.URL}", "main has no database shop")

	add := func(name string) store.ManagedDatabase {
		t.Helper()
		db, err := svc.st.AddManagedDatabase(ctx, d.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	catalog, err := svc.Catalog(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	user := catalog.Users[0]
	// Names a sync takes over from the server may have dots, dashes, dollars and capitals,
	// and may read like a field.
	for _, name := range []string{"shop", "shop.v2", "my-shop", "Shop$1", "URL", "a.URL"} {
		db := add(name)
		refused("${db.main."+name+".URL}", "app has no access to database "+name)
		if err := svc.st.SetDatabaseGrant(ctx, user.ID, db.ID, "full"); err != nil {
			t.Fatal(err)
		}
		means("${db.main."+name+".URL}", url(name))
		means("x-${db.main."+name+".DATABASE}:${db.main."+name+".PORT}", "x-"+name+":5432")
	}
	// Two databases of one instance in the same value, and the first one still as before.
	means("${db.main.shop.DATABASE} ${db.main.DATABASE} ${db.main.my-shop.DATABASE}", "shop app my-shop")
	means("${db.main.URL}", url("app"))
	refused("${db.main.shop.NOPE}", "unknown database connection field")
	refused("${db.main.shop}", "invalid database reference")
	refused("${db.main..URL}", "invalid database reference")

	// A database kept for another user is not given to an app, nor is that user's password.
	private := add("payroll")
	hr, err := svc.st.AddDatabaseUser(ctx, d.ID, "hr", "hr-password", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SetDatabaseGrant(ctx, hr.ID, private.ID, "full"); err != nil {
		t.Fatal(err)
	}
	refused("${db.main.payroll.URL}", "app has no access to database payroll")

	// A database of an instance the app does not reach is as unknown as the instance.
	other, err := svc.st.CreateProject(ctx, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveEnvironment(ctx, svc.st, other.ID, map[string]string{"X": "${db.main.shop.URL}"}); err == nil || !strings.Contains(err.Error(), "does not exist on this network") {
		t.Fatalf("another project: %v", err)
	}
}

// Databases that already share a name, from before the check, keep working, and renaming
// one of them ends it.
func TestRenameEndsANameClash(t *testing.T) {
	svc, h, p := sharedService(t)
	ctx := t.Context()
	q, err := svc.st.CreateProject(ctx, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	pg := createOn(t, svc, p, "main", ptr(""))
	redis := input(q, "redis", "8")
	redis.VPC = ptr("")
	cache, err := svc.Create(ctx, redis)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	setShared(t, svc, pg, true)
	if err := svc.st.KeepDBInstanceShared(ctx, cache.ID); err != nil {
		t.Fatal(err)
	}
	app := store.App{ID: "app", ProjectID: q.ID, VPC: ptr("")}
	host := func(name string) (string, error) {
		out, err := ResolveAppEnvironment(ctx, svc.st, app, map[string]string{"X": "${db." + name + ".HOST}"})
		return out["X"], err
	}
	if _, err := host("main"); !errors.Is(err, ErrReference) {
		t.Fatalf("clash: %v", err)
	}

	// Neither is locked by the clash.
	for _, action := range []string{"stop", "start"} {
		if err := svc.Action(ctx, cache.ID, action); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
	}
	if _, err := svc.SetShared(ctx, cache.ID, true); err != nil {
		t.Fatalf("still shared: %v", err)
	}
	// Closing one that fails leaves it shown as open, although its name is taken.
	h.ShareError = errors.New("docker is away")
	if _, err := svc.SetShared(ctx, cache.ID, false); err == nil {
		t.Fatal("closed without Docker")
	}
	h.ShareError = nil
	if got, err := svc.st.GetDBInstance(ctx, cache.ID); err != nil || !got.Shared {
		t.Fatalf("shown as closed: %+v %v", got, err)
	}

	specs := len(h.specs)
	got, err := svc.Rename(ctx, cache.ID, "cache")
	if err != nil || got.Name != "cache" || got.ID != cache.ID || len(h.specs) != specs {
		t.Fatalf("rename = %+v, %v", got, err)
	}
	for name, d := range map[string]store.DBInstance{"main": pg, "cache": cache} {
		if got, err := host(name); err != nil || got != ContainerName(d.ID) {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}

	// A new name is held to the same rule: in the project, on the VPC, among the shared.
	if _, err := svc.Rename(ctx, cache.ID, "main"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("shared: %v", err)
	}
	createOn(t, svc, p, "web-one", ptr("web"))
	two := createOn(t, svc, q, "web-two", ptr("web"))
	if _, err := svc.Rename(ctx, two.ID, "web-one"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("on the VPC: %v", err)
	}
	if _, err := svc.Rename(ctx, two.ID, "cache"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("in the project: %v", err)
	}
	if _, err := svc.Rename(ctx, two.ID, "Bad.Name"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid name: %v", err)
	}
	if got, err := svc.Rename(ctx, two.ID, "web-two"); err != nil || got.Name != "web-two" {
		t.Fatalf("its own name: %v", err)
	}
	if !svc.acquire(two.ID) {
		t.Fatal("busy")
	}
	if _, err := svc.Rename(ctx, two.ID, "later"); !errors.Is(err, ErrBusy) {
		t.Fatalf("during an operation: %v", err)
	}
	svc.release(two.ID)
}
