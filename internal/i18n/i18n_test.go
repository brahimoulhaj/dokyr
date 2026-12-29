package i18n

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslate(t *testing.T) {
	catalogs["xx"] = map[string]string{
		"not found":                            "introuvable",
		"Fetching branch %s":                   "Récupération de la branche %s",
		"push to %s; the app deploys %s":       "l’app déploie %[2]s, pas %[1]s",
		"Build variables: %d plain, %d secret": "Variables : %d simples, %d secrètes",
		"%d%% of %s":                           "%d %% de %s",
		"Deploying %s":                         "Déploiement de %s",
		"Deploying %s (image %s)":              "Déploiement de %s (image %s)",
		"untranslated":                         "",
	}
	defer func() { delete(catalogs, "xx"); delete(ready, "xx") }()
	for _, tc := range [][2]string{
		{"not found", "introuvable"},
		{"Fetching branch release/2.0", "Récupération de la branche release/2.0"},
		{"push to dev; the app deploys main", "l’app déploie main, pas dev"},
		{"Build variables: 3 plain, 1 secret", "Variables : 3 simples, 1 secrètes"},
		{"80% of disk", "80 % de disk"},
		{"Deploying web (image nginx:1.27)", "Déploiement de web (image nginx:1.27)"}, // the more specific pattern
		{"Deploying web", "Déploiement de web"},
		{"untranslated", "untranslated"},
		{"something else", "something else"},
		{"", ""},
	} {
		if got := Translate("xx", tc[0]); got != tc[1] {
			t.Errorf("Translate(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := Translate("en", "not found"); got != "not found" {
		t.Errorf("English = %q", got)
	}
	if got := Translate("zz", "not found"); got != "not found" {
		t.Errorf("unknown language = %q", got)
	}
}

func TestFromRequest(t *testing.T) {
	catalogs["xx"] = map[string]string{}
	defer delete(catalogs, "xx")
	for _, tc := range []struct{ cookie, header, want string }{
		{"", "", "en"}, {"xx", "", "xx"}, {"", "xx-CA,en;q=0.8", "xx"}, {"", "de, xx;q=0.5", "xx"},
		{"nope", "xx", "xx"}, {"en", "xx", "en"}, {"", "de", "en"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if tc.cookie != "" {
			r.Header.Set("Cookie", Cookie+"="+tc.cookie)
		}
		r.Header.Set("Accept-Language", tc.header)
		if got := FromRequest(r); got != tc.want {
			t.Errorf("cookie %q, header %q = %q, want %q", tc.cookie, tc.header, got, tc.want)
		}
	}
}

// In a right-to-left sentence a reference is shown with its signs on the wrong side, as
// {db.main.URL}$, unless it is isolated.
func TestArabicIsolatesReferences(t *testing.T) {
	const ref = "${db.main.shop.URL}"
	for _, text := range []string{
		"the database server main has no database shop (" + ref + ")",
		"the user app has no access to database shop of main; give it access under Databases & users (" + ref + ")",
		"2 databases accessible from all projects are named main; rename all but one (" + ref + ")",
		"2 databases on this network are named main; rename all but one (" + ref + ")",
	} {
		if got := Translate("ar", text); !strings.Contains(got, "\u2066"+ref+"\u2069") {
			t.Errorf("Translate(%q) = %q", text, got)
		}
	}
}
