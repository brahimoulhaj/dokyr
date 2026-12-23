package databases

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"app/internal/database"
	"app/internal/store"
	"app/services"
)

func Adminer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost {
		origin, err := url.Parse(r.Header.Get("Origin"))
		site := r.Header.Get("Sec-Fetch-Site")
		if err != nil || (site != "same-origin" && origin.Host != r.Host) ||
			(origin.Host != "" && origin.Host != r.Host) {
			http.Error(w, "Cross-origin request blocked", http.StatusForbidden)
			return
		}
	}
	st := services.Store(ctx)
	id := r.PathValue("id")
	if err := st.InOrg(ctx, store.KindDatabase, id); err != nil {
		http.NotFound(w, r)
		return
	}
	d, err := st.GetDBInstance(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	svc := services.From(ctx).Databases
	if svc == nil {
		http.Error(w, "Adminer is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if d.Status != "running" || d.DesiredState != "running" || svc.Runtime(ctx, d.ID) != "running" {
		http.Error(w, "Start the database before opening Adminer", http.StatusConflict)
		return
	}
	creds, err := st.DBInstanceCredentials(ctx, id)
	if err != nil {
		http.Error(w, "Database credentials are unavailable", http.StatusBadGateway)
		return
	}
	address, key, err := svc.Adminer(ctx, d)
	if err != nil {
		http.Error(w, "Adminer is unavailable", http.StatusBadGateway)
		return
	}
	target, err := url.Parse(address)
	if err != nil {
		http.Error(w, "Adminer is unavailable", http.StatusBadGateway)
		return
	}
	driver := "server"
	if d.Engine == "postgres" {
		driver = "pgsql"
	}
	connection, _ := json.Marshal(map[string]string{"driver": driver, "server": database.ContainerName(d.ID), "username": d.Username, "password": creds["password"], "database": d.DatabaseName})
	prefix := "/databases/" + d.ID + "/adminer/"
	adminerProxy(target, key, base64.StdEncoding.EncodeToString(connection), prefix).ServeHTTP(w, r.WithContext(ctx))
}

// adminerProxy forwards only Adminer's own cookies and trusted connection metadata.
func adminerProxy(target *url.URL, key, connection, prefix string) *httputil.ReverseProxy {
	// Cookies are scoped to the instance, and the panel session never reaches PHP.
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.URL.Path = "/index.php"
			p.Out.URL.RawPath = ""
			p.Out.Header.Del("Authorization")
			p.Out.Header.Del("Cookie")
			for _, c := range p.In.Cookies() {
				if c.Name == "panel_adminer" || strings.HasPrefix(c.Name, "adminer_") {
					p.Out.AddCookie(c)
				}
			}
			p.Out.Header.Set("X-Panel-Gateway", key)
			p.Out.Header.Set("X-Panel-Connection", connection)
			p.Out.Header.Set("X-Panel-Path", prefix)
			p.Out.Header.Set("X-Panel-Https", "0")
			if p.In.TLS != nil || p.In.Header.Get("X-Forwarded-Proto") == "https" {
				p.Out.Header.Set("X-Panel-Https", "1")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Set("Cache-Control", "no-store")
			// Not "no-referrer": with it, browsers send "Origin: null" on Adminer's form
			// POSTs (edit, delete) and sameOrigin rejects them as cross-origin.
			// "same-origin" still keeps Adminer URLs from leaking to other sites.
			resp.Header.Set("Referrer-Policy", "same-origin")
			cookies := resp.Cookies()
			resp.Header.Del("Set-Cookie")
			for _, c := range cookies {
				if c.Name == "panel_adminer" || strings.HasPrefix(c.Name, "adminer_") {
					c.Path, c.Domain, c.HttpOnly, c.SameSite = prefix, "", true, http.SameSiteStrictMode
					resp.Header.Add("Set-Cookie", c.String())
				}
			}
			if location := resp.Header.Get("Location"); location != "" {
				u, err := url.Parse(location)
				if err == nil && (u.Host == "" || u.Host == target.Host) {
					u.Scheme, u.Host = "", ""
					if strings.HasPrefix(u.Path, "/") || u.Path == "index.php" {
						u.Path = prefix
					}
					resp.Header.Set("Location", u.String())
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			http.Error(w, "Adminer is unavailable; try opening it again", http.StatusBadGateway)
		},
	}
}
