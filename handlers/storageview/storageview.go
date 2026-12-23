package storageview

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/events"

	"app/internal/proxy"
	"app/internal/storage"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

type Query struct {
	Tab string `json:"tab"`
}

type ObjectStoreInput struct {
	Enabled bool   `json:"enabled"`
	Domain  string `json:"domain"`
	TLSMode string `json:"tls_mode"`
}

type ConnectionInput struct {
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	UseSSL    *bool  `json:"use_ssl"`
	PathStyle bool   `json:"path_style"`
}

// CheckConnection tries a connection before it is saved: storage.Test, unless a test swaps it.
var CheckConnection = storage.Test

var (
	endpointPattern  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[0-9]{1,5})?$`)
	bucketPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionPattern    = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)
	prefixPattern    = regexp.MustCompile(`^[A-Za-z0-9._/-]{0,200}$`)
	errConnectionUse = "this connection is used by the registry, backup schedules or saved database backups"
)

func Index(r *web.Request) *web.Response {
	st := services.Store(r)
	settings, err := st.GetObjectStoreSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	connections, err := st.ListS3Connections(r)
	if err != nil {
		return web.Fail(err)
	}

	q, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	tab := "overview"
	switch q.Tab {
	case "buckets", "keys", "connections":
		tab = q.Tab
	}

	state, endpoint := "off", ""
	if svc := services.From(r); svc != nil && svc.ObjectStore != nil {
		state, endpoint = svc.ObjectStore.State(r), svc.ObjectStore.Endpoint()
	} else if settings.Enabled {
		state = "running"
	}
	if settings.TLSMode == "" {
		settings.TLSMode = store.TLSAuto
	}

	list := make([]connectionJSON, len(connections))
	for i, c := range connections {
		list[i] = toConnectionJSON(c)
	}

	return inertia.Render("Storage", inertia.Props{
		"tab": tab,
		"object_store": objectStoreJSON{
			Enabled: settings.Enabled, Domain: settings.Domain, TLSMode: settings.TLSMode,
			State: state, Endpoint: endpoint, ConnectionID: settings.ConnectionID,
		},
		"connections": list,
	})
}

type objectStoreJSON struct {
	Enabled      bool   `json:"enabled"`
	Domain       string `json:"domain"`
	TLSMode      string `json:"tls_mode"`
	State        string `json:"state"`
	Endpoint     string `json:"endpoint"`
	ConnectionID string `json:"connection_id"`
}

type connectionJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Endpoint  string    `json:"endpoint"`
	Region    string    `json:"region"`
	Bucket    string    `json:"bucket"`
	Prefix    string    `json:"prefix"`
	AccessKey string    `json:"access_key"`
	UseSSL    bool      `json:"use_ssl"`
	PathStyle bool      `json:"path_style"`
	CreatedAt time.Time `json:"created_at"`
}

func toConnectionJSON(c store.S3Connection) connectionJSON {
	return connectionJSON{
		ID: c.ID, Name: c.Name, Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, Prefix: c.Prefix,
		AccessKey: c.AccessKey, UseSSL: c.UseSSL, PathStyle: c.PathStyle, CreatedAt: c.CreatedAt,
	}
}

func UpdateObjectStore(r *web.Request) *web.Response {
	if !isAdmin(r) {
		return web.Abort(http.StatusForbidden)
	}

	in, err := r.Bind[ObjectStoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	tlsMode := strings.TrimSpace(in.TLSMode)
	if tlsMode == "" {
		tlsMode = store.TLSAuto
	}
	if !store.ValidTLSMode(tlsMode) {
		return web.Invalid("tls_mode", `tls_mode must be "auto" or "http_only"`)
	}
	if domain != "" {
		if fail := checkDomain(r, domain); fail != nil {
			return fail
		}
	}

	if svc := services.From(r); svc != nil && svc.ObjectStore != nil {
		if _, err := svc.ObjectStore.Configure(r, in.Enabled, domain, tlsMode); err != nil {
			return web.Redirect("/storage?tab=builtin").With("status", "storage-error: "+err.Error())
		}
		arg := ""
		if in.Enabled {
			arg = "enabled"
		}
		if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "storage.apply", Resource: "storage", Argument: arg, Label: "Update storage", Href: "/storage"}); err != nil {
			return web.Invalid("enabled", err.Error())
		}
	} else {
		if err := services.Store(r).SetObjectStoreSettings(r, store.ObjectStoreSettings{
			Enabled: in.Enabled,
			Domain:  domain,
			TLSMode: tlsMode,
		}); err != nil {
			return web.Fail(err)
		}
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=builtin").With("status", "storage-updated")
}

func checkDomain(r *web.Request, domain string) *web.Response {
	if err := proxy.ValidHost(domain); err != nil {
		return web.Invalid("domain", "domain must be a hostname of its own like s3.example.com")
	}
	st := services.Store(r)
	panel, _, err := st.GetSetting(r, store.SettingPanelDomain)
	if err != nil {
		return web.Fail(err)
	}
	registry, err := st.GetRegistrySettings(r)
	if err != nil {
		return web.Fail(err)
	}
	if domain == panel || registry.Enabled && domain == registry.Domain {
		return web.Invalid("domain", "this hostname is used by the panel or the registry; the storage needs one of its own")
	}
	if mailHost, err := st.MailHost(r); err != nil {
		return web.Fail(err)
	} else if mailHost != "" && domain == mailHost {
		return web.Invalid("domain", "this hostname is the mail server's domain")
	}
	if taken, err := st.HostRouted(r, domain); err != nil {
		return web.Fail(err)
	} else if taken {
		return web.Invalid("domain", "this hostname is already used by an app")
	}
	return nil
}

func StoreConnection(r *web.Request) *web.Response {
	form, err := r.Bind[ConnectionInput]()
	if err != nil {
		return web.Fail(err)
	}

	endpoint := strings.ToLower(strings.TrimSpace(form.Endpoint))
	useSSL := form.UseSSL == nil || *form.UseSSL
	if after, ok := strings.CutPrefix(endpoint, "https://"); ok {
		endpoint, useSSL = after, true
	} else if after, ok := strings.CutPrefix(endpoint, "http://"); ok {
		endpoint, useSSL = after, false
	}
	input := store.S3Input{
		S3Connection: store.S3Connection{
			Name:      strings.TrimSpace(form.Name),
			Endpoint:  strings.TrimSuffix(endpoint, "/"),
			Region:    strings.TrimSpace(form.Region),
			Bucket:    strings.TrimSpace(form.Bucket),
			Prefix:    strings.Trim(strings.TrimSpace(form.Prefix), "/"),
			AccessKey: strings.TrimSpace(form.AccessKey),
			UseSSL:    useSSL,
			PathStyle: form.PathStyle,
		},
		SecretKey: form.SecretKey,
	}
	if input.Name == "" {
		input.Name = input.Bucket
	}
	switch {
	case len(input.Endpoint) > 253 || !endpointPattern.MatchString(input.Endpoint):
		return web.Invalid("endpoint", "endpoint must be a host like s3.amazonaws.com or minio.example.com:9000")
	case !bucketPattern.MatchString(input.Bucket):
		return web.Invalid("bucket", "bucket must be a valid bucket name (3–63 lowercase letters, digits, dots and dashes)")
	case !regionPattern.MatchString(input.Region):
		return web.Invalid("region", "region must be like us-east-1, or empty")
	case !prefixPattern.MatchString(input.Prefix) || strings.Contains(input.Prefix, ".."):
		return web.Invalid("prefix", "prefix must be a folder path like backups/panel, or empty")
	case input.AccessKey == "" || len(input.AccessKey) > 256 || strings.ContainsAny(input.AccessKey, " \t\r\n"):
		return web.Invalid("access_key", "access_key is required")
	case input.SecretKey == "" || len(input.SecretKey) > 1024 || strings.ContainsAny(input.SecretKey, "\r\n"):
		return web.Invalid("secret_key", "secret_key is required")
	case len(input.Name) > 64:
		return web.Invalid("name", "name must be at most 64 characters")
	}

	builtIn := false
	if svc := services.From(r); svc != nil && svc.ObjectStore != nil {
		builtIn = input.Endpoint == svc.ObjectStore.Endpoint()
	}
	if !builtIn && !isAdmin(r) {
		if fail := mayReach(r, input.Endpoint); fail != nil {
			return fail
		}
	}
	if err := checkConnection(r, input); err != nil {
		return web.Invalid("connection", "the connection check failed: "+err.Error())
	}

	if _, err := services.Store(r).CreateS3Connection(r, input); errors.Is(err, store.ErrConflict) {
		return web.Invalid("name", "an S3 connection with this name already exists")
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=connections")
}

func checkConnection(ctx context.Context, in store.S3Input) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return CheckConnection(ctx, in)
}

// TestConnection runs the check again on a saved connection.
func TestConnection(r *web.Request) *web.Response {
	if err := services.Store(r).InOrg(r, store.KindS3Connection, r.PathValue("id")); err != nil {
		return web.Abort(http.StatusNotFound)
	}
	in, err := services.Store(r).S3Secret(r, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	if r.URL.Query().Get("background") == "1" {
		id, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: "storage.test", Resource: "s3:" + r.PathValue("id"), Argument: r.PathValue("id"), Label: "Test " + in.Name, Href: "/storage?tab=connections"})
		if err != nil {
			return web.Abortf(http.StatusConflict, "%s", err.Error())
		}
		return web.JSON(map[string]string{"id": id}).WithStatus(http.StatusAccepted)
	}
	if err := checkConnection(r, in); err != nil {
		return web.Abortf(http.StatusBadGateway, "the connection check failed: %s", err.Error())
	}
	return web.JSON(map[string]bool{"ok": true})
}

func DestroyConnection(r *web.Request) *web.Response {
	if err := services.Store(r).DeleteS3Connection(r, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if errors.Is(err, store.ErrConflict) {
		return web.Redirect("/storage?tab=connections").With("status", "storage-error: "+errConnectionUse)
	} else if err != nil {
		return web.Fail(err)
	}

	dispatchStorageChanged(r)
	return web.Redirect("/storage?tab=connections")
}

func isAdmin(r *web.Request) bool {
	team := teams.FromContext(r)
	return team != nil && (team.Role == models.Owner || team.Role == models.Admin)
}

func dispatchStorageChanged(r *web.Request) {
	if team := teams.FromContext(r); team != nil {
		_ = event.Dispatch(r, events.ResourceChanged{
			OrgID:    team.ID,
			Resource: "storage",
		})
	}
}
