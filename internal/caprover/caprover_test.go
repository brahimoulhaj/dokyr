package caprover

import (
	"os"
	"slices"
	"strings"
	"testing"

	"panel/internal/store"
)

func TestConvert(t *testing.T) {
	raw, err := os.ReadFile("testdata/config-captain.json")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(raw)
	if err != nil {
		t.Fatal(err)
	}
	if res.RootDomain != "example.ma" {
		t.Errorf("root = %q", res.RootDomain)
	}
	var names []string
	byName := map[string]App{}
	for _, a := range res.Apps {
		names = append(names, a.Input.Name)
		byName[a.Input.Name] = a
	}
	// A version 0 with an image is a one-click app deployed once; one without any is a placeholder.
	if !slices.Equal(names, []string{"cache", "mail", "shop-api", "shop-db"}) {
		t.Fatalf("apps = %v", names)
	}

	api := byName["shop-api"]
	if api.Input.Image != "ghcr.io/acme/shop:5df32ad" || api.Input.Port != 8000 || !api.Web {
		t.Errorf("shop-api = %+v", api.Input)
	}
	if api.Input.Environment["WORKERS"] != "4" || !strings.Contains(api.Input.Environment["DATABASE_URL"], "srv-captain--shop-db") {
		t.Errorf("env = %v", api.Input.Environment)
	}
	if !slices.Equal(api.Input.Aliases, []string{"srv-captain--shop-api"}) || api.Service != "srv-captain--shop-api" {
		t.Errorf("aliases = %v", api.Input.Aliases)
	}
	if !slices.Equal(api.Domains, []string{"shop-api.example.ma", "api.shop.ma"}) {
		t.Errorf("domains = %v", api.Domains)
	}

	db := byName["shop-db"]
	if db.Web || len(db.Domains) != 0 {
		t.Errorf("shop-db is a web app: %+v", db)
	}
	if len(db.Input.Mounts) != 1 || db.Input.Mounts[0] != (store.AppMount{Type: "volume", Source: "captain--shop-db-data", Target: "/var/lib/postgresql/data"}) {
		t.Errorf("mounts = %+v", db.Input.Mounts)
	}
	if len(db.Input.Ports) != 1 || db.Input.Ports[0] != (store.AppPort{HostPort: 2345, ContainerPort: 5432, Protocol: "tcp"}) {
		t.Errorf("ports = %+v", db.Input.Ports)
	}

	if c := byName["cache"]; c.Web || len(c.Domains) != 0 {
		t.Errorf("a database is web: %+v", c)
	}
	if _, ok := byName["dev-api"]; ok {
		t.Error("the placeholder was moved")
	}
	mail := byName["mail"]
	if len(mail.Input.Ports) != 2 || mail.Input.Ports[1].Protocol != "tcp" {
		t.Errorf("mail ports = %+v", mail.Input.Ports)
	}
	var built, scaled, placeholder bool
	for _, n := range res.Notes {
		built = built || n.App == "mail" && strings.Contains(n.Text, "built by CapRover")
		scaled = scaled || n.App == "shop-api" && strings.Contains(n.Text, "2 instances")
		placeholder = placeholder || n.App == "placeholder" && strings.Contains(n.Text, "never deployed")
	}
	if !built || !scaled || !placeholder {
		t.Errorf("notes = %+v", res.Notes)
	}
}

func TestConvertRefuses(t *testing.T) {
	for _, raw := range []string{`not json`, `{}`, `{"appDefinitions": {"x": {"deployedVersion": 0}}}`} {
		if _, err := Convert([]byte(raw)); err == nil {
			t.Errorf("%s: no error", raw)
		}
	}
}
