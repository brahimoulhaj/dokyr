package dokploy

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// FetchOptions configures how Fetch talks to a Dokploy server.
type FetchOptions struct {
	ProjectIDs  []string     // optional filter by projectId or project name
	Sources     []string     // optional filter by App.Source, see Snapshot.Only
	InsecureTLS bool         // allow self-signed TLS certificates on local/private Dokploy
	HTTPClient  *http.Client // optional custom client (used in tests)
	// AllowAddr, when set, refuses each address a connection is about to be made to. It
	// sees the address itself, so a name cannot resolve to another one in between.
	AllowAddr func(netip.Addr) error
}

const maxResponseBytes = 8 << 20

// Fetch pulls projects and full details for every application, database and Compose stack from a live
// Dokploy server using its REST API (x-api-key authentication).
func Fetch(ctx context.Context, baseURL, apiKey string, opts FetchOptions) (Snapshot, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return Snapshot{}, errors.New("dokploy url is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return Snapshot{}, errors.New("dokploy url must be an http:// or https:// URL")
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return Snapshot{}, errors.New("dokploy api_key is required")
	}

	client := opts.HTTPClient
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		if opts.InsecureTLS {
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user-requested for local/self-signed Dokploy
		}
		if opts.AllowAddr != nil {
			tr.Proxy = nil // the address dialled would be the proxy's
			tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
				to, err := netip.ParseAddrPort(address)
				if err != nil {
					return err
				}
				return opts.AllowAddr(to.Addr())
			}}).DialContext
		}
		client = &http.Client{Timeout: 30 * time.Second, Transport: tr}
	}

	// Never follow a redirect: it could lead to an address the caller may not reach, and
	// the API key would go there too.
	direct := *client
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	c := &apiClient{baseURL: baseURL, apiKey: apiKey, http: &direct}
	var projects []Project
	if err := c.get(ctx, "/api/project.all", nil, &projects); err != nil {
		return Snapshot{}, fmt.Errorf("fetch Dokploy projects: %w", err)
	}

	projects = Snapshot{Projects: projects}.Only(opts.Sources).Projects

	filter := map[string]bool{}
	for _, id := range opts.ProjectIDs {
		if s := strings.TrimSpace(id); s != "" {
			filter[s] = true
		}
	}

	for pi := range projects {
		proj := &projects[pi]
		if len(filter) > 0 && !filter[proj.ProjectID] && !filter[proj.Name] {
			continue
		}
		// Hydrate resources in environments (newer Dokploy).
		for ei := range proj.Environments {
			if err := c.hydrateEnvironment(ctx, &proj.Environments[ei]); err != nil {
				return Snapshot{}, err
			}
		}
		// Hydrate resources directly on the project (older Dokploy).
		if len(proj.Environments) == 0 {
			tmp := Environment{
				Applications: proj.Applications,
				Postgres:     proj.Postgres,
				MySQL:        proj.MySQL,
				MariaDB:      proj.MariaDB,
				Mongo:        proj.Mongo,
				Redis:        proj.Redis,
				Compose:      proj.Compose,
			}
			if err := c.hydrateEnvironment(ctx, &tmp); err != nil {
				return Snapshot{}, err
			}
			proj.Applications = tmp.Applications
			proj.Postgres = tmp.Postgres
			proj.MySQL = tmp.MySQL
			proj.MariaDB = tmp.MariaDB
			proj.Mongo = tmp.Mongo
			proj.Redis = tmp.Redis
			proj.Compose = tmp.Compose
		}
	}
	return Snapshot{Projects: projects}, nil
}

type apiClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

func (c *apiClient) hydrateEnvironment(ctx context.Context, env *Environment) error {
	for i, a := range env.Applications {
		if a.ApplicationID == "" {
			continue
		}
		var full Application
		if err := c.get(ctx, "/api/application.one", url.Values{"applicationId": {a.ApplicationID}}, &full); err != nil {
			return fmt.Errorf("fetch application %s: %w", a.Name, err)
		}
		env.Applications[i] = full
	}
	for i, st := range env.Compose {
		if st.ComposeID == "" {
			continue
		}
		full := Compose{only: st.only}
		q := url.Values{"composeId": {st.ComposeID}}
		if err := c.get(ctx, "/api/compose.one", q, &full); err != nil {
			return fmt.Errorf("fetch Compose stack %s: %w", st.Name, err)
		}
		// The file as Dokploy deploys it. It needs a right on Dokploy that reading does not,
		// and the stack's repository on Dokploy's disk: without them only this stack is left
		// out, and one written in Dokploy still has its own file.
		var file *string
		if full.convErr = c.get(ctx, "/api/compose.getConvertedCompose", q, &file); full.convErr == nil && file != nil {
			full.Converted = *file
		}
		env.Compose[i] = full
	}
	if err := c.hydrateDBs(ctx, "postgres", "/api/postgres.one", "postgresId", env.Postgres); err != nil {
		return err
	}
	if err := c.hydrateDBs(ctx, "mysql", "/api/mysql.one", "mysqlId", env.MySQL); err != nil {
		return err
	}
	if err := c.hydrateDBs(ctx, "mariadb", "/api/mariadb.one", "mariadbId", env.MariaDB); err != nil {
		return err
	}
	if err := c.hydrateDBs(ctx, "mongo", "/api/mongo.one", "mongoId", env.Mongo); err != nil {
		return err
	}
	if err := c.hydrateDBs(ctx, "redis", "/api/redis.one", "redisId", env.Redis); err != nil {
		return err
	}
	return nil
}

func (c *apiClient) hydrateDBs(ctx context.Context, engine, endpoint, param string, list []Database) error {
	for i, db := range list {
		id := db.id()
		if id == "" {
			list[i].Engine = engine
			continue
		}
		var full Database
		if err := c.get(ctx, endpoint, url.Values{param: {id}}, &full); err != nil {
			return fmt.Errorf("fetch %s %s: %w", engine, db.Name, err)
		}
		full.Engine = engine
		list[i] = full
	}
	return nil
}

func (c *apiClient) get(ctx context.Context, endpoint string, q url.Values, dst any) error {
	u := c.baseURL + endpoint
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-key", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxResponseBytes {
		return errors.New("Dokploy response exceeded 8 MiB limit")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("Dokploy rejected the API key (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("Dokploy redirected the request (HTTP %d); use the address it redirects to as the url", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("Dokploy returned HTTP %d: %s", resp.StatusCode, msg)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode %s: %w", endpoint, err)
	}
	return nil
}
