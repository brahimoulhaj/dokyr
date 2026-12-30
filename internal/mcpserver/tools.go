package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Inputs. Field names follow the HTTP API, so what an agent learns from one carries over
// to the other (and to api_request). A field without omitempty is required.

type noInput struct{}

type projectID struct {
	ProjectID string `json:"project_id" jsonschema:"ID of the project"`
}

type appID struct {
	AppID string `json:"app_id" jsonschema:"ID of the app"`
}

type deploymentID struct {
	DeploymentID string `json:"deployment_id" jsonschema:"ID of the deployment"`
}

type databaseID struct {
	DatabaseID string `json:"database_id" jsonschema:"ID of the database instance"`
}

type routeID struct {
	RouteID string `json:"route_id" jsonschema:"ID of the route"`
}

type searchInput struct {
	Query string `json:"query" jsonschema:"text to look for in names of projects, apps, databases and domains"`
}

type projectInput struct {
	Name        string `json:"name" jsonschema:"project name"`
	Description string `json:"description,omitempty" jsonschema:"what the project is for"`
}

type projectUpdate struct {
	ProjectID   string  `json:"project_id" jsonschema:"ID of the project"`
	Name        *string `json:"name,omitempty" jsonschema:"new name"`
	Description *string `json:"description,omitempty" jsonschema:"new description"`
}

type projectEnv struct {
	ProjectID   string            `json:"project_id" jsonschema:"ID of the project"`
	Environment map[string]string `json:"environment" jsonschema:"every shared variable, NAME to value; this replaces the whole set, so send the ones to keep too"`
	Inherit     bool              `json:"inherit,omitempty" jsonschema:"true: every app of the project gets all of them, its own values winning"`
}

// appSettings are the settings of an app the HTTP API takes on create and update.
// Only the fields sent are changed.
type appSettings struct {
	Name           *string            `json:"name,omitempty" jsonschema:"app name, unique in its project"`
	SourceType     *string            `json:"source_type,omitempty" jsonschema:"image or git"`
	Image          *string            `json:"image,omitempty" jsonschema:"image reference for an image app, e.g. nginx:1.27"`
	RegistryID     *string            `json:"registry_id,omitempty" jsonschema:"ID of a saved registry for a private image"`
	GitSourceID    *string            `json:"git_source_id,omitempty" jsonschema:"ID of a Git connection for a private repository"`
	GitRepository  *string            `json:"git_repository,omitempty" jsonschema:"repository, e.g. owner/name or an https URL"`
	GitBranch      *string            `json:"git_branch,omitempty" jsonschema:"branch to build"`
	Builder        *string            `json:"builder,omitempty" jsonschema:"auto, dockerfile, railpack, nixpacks, buildpacks or static"`
	BuildContext   *string            `json:"build_context,omitempty" jsonschema:"folder of the repository to build"`
	DockerfilePath *string            `json:"dockerfile_path,omitempty" jsonschema:"Dockerfile path for the dockerfile builder"`
	StartCommand   *string            `json:"start_command,omitempty" jsonschema:"command that replaces the image's own"`
	RunAs          *string            `json:"run_as,omitempty" jsonschema:"user the container runs as, e.g. 1000:1000; empty for the image's own"`
	Groups         *[]string          `json:"groups,omitempty" jsonschema:"more groups for that user, by ID or name, e.g. the server's docker group to use a mounted Docker socket"`
	Port           *int               `json:"port,omitempty" jsonschema:"port the app listens on inside its container; 0 or left out at creation, it is read from the image"`
	CPULimit       *float64           `json:"cpu_limit,omitempty" jsonschema:"CPU cores, 0 for unlimited"`
	MemoryLimitMB  *int64             `json:"memory_limit_mb,omitempty" jsonschema:"memory in MB, 0 for unlimited"`
	Environment    *map[string]string `json:"environment,omitempty" jsonschema:"variables, NAME to value; replaces the app's own set"`
	WatchPaths     *[]string          `json:"watch_paths,omitempty" jsonschema:"Git apps: a push deploys only when it touches one of these paths"`
	Mounts         *[]map[string]any  `json:"mounts,omitempty" jsonschema:"volumes, as the HTTP API takes them: {type: volume, source, target, read_only}"`
	Processes      *[]map[string]any  `json:"processes,omitempty" jsonschema:"extra processes such as queue workers: {name, command}"`
}

type appCreate struct {
	ProjectID string `json:"project_id" jsonschema:"ID of the project the app goes in"`
	appSettings
}

type appUpdate struct {
	AppID string `json:"app_id" jsonschema:"ID of the app"`
	appSettings
}

type templateCreate struct {
	ProjectID string `json:"project_id" jsonschema:"ID of the project the apps go in"`
	Template  string `json:"template" jsonschema:"template ID, from list_templates"`
	Name      string `json:"name,omitempty" jsonschema:"name of the app; the template's ID when empty"`
}

type appAction struct {
	AppID  string `json:"app_id" jsonschema:"ID of the app"`
	Action string `json:"action" jsonschema:"start, stop or restart"`
}

type appLogs struct {
	AppID   string `json:"app_id" jsonschema:"ID of the app"`
	Tail    int    `json:"tail,omitempty" jsonschema:"how many of the last lines, 1 to 1000; 200 when empty"`
	Process string `json:"process,omitempty" jsonschema:"name of one of the app's extra processes instead of the main container"`
}

type deploymentLog struct {
	DeploymentID string `json:"deployment_id" jsonschema:"ID of the deployment"`
	Tail         int    `json:"tail,omitempty" jsonschema:"how many of the last lines; 300 when empty"`
}

type metricsInput struct {
	AppID string `json:"app_id" jsonschema:"ID of the app"`
	Range string `json:"range,omitempty" jsonschema:"1h, 6h, 24h, 7d or 30d; 1h when empty"`
}

type activityInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many of the latest events, 1 to 200; 50 when empty"`
}

type databaseCreate struct {
	ProjectID    string  `json:"project_id" jsonschema:"ID of the project"`
	Name         string  `json:"name" jsonschema:"instance name"`
	Engine       string  `json:"engine" jsonschema:"engine ID from list_database_engines, e.g. postgres, mysql, mariadb or redis"`
	Version      string  `json:"version,omitempty" jsonschema:"engine version; the newest when empty"`
	DatabaseName string  `json:"database_name,omitempty" jsonschema:"first database to create"`
	Username     string  `json:"username,omitempty" jsonschema:"first user to create"`
	CPULimit     float64 `json:"cpu_limit,omitempty" jsonschema:"CPU cores, 0 for unlimited"`
	MemoryMB     int64   `json:"memory_mb,omitempty" jsonschema:"memory in MB, 0 for unlimited"`
}

type databaseAction struct {
	DatabaseID string `json:"database_id" jsonschema:"ID of the database instance"`
	Action     string `json:"action" jsonschema:"start, stop or restart"`
}

type routeInput struct {
	Hostname    string `json:"hostname" jsonschema:"domain, e.g. shop.example.com, or *.example.com for every other subdomain"`
	Path        string `json:"path,omitempty" jsonschema:"path prefix, / when empty"`
	AppID       string `json:"app_id" jsonschema:"ID of the app that answers"`
	StripPrefix bool   `json:"strip_prefix,omitempty" jsonschema:"remove the path prefix before passing the request on"`
	TLSMode     string `json:"tls_mode,omitempty" jsonschema:"auto (HTTPS, the default) or http_only, for a hostname with no route yet"`
}

type routeUpdate struct {
	RouteID string `json:"route_id" jsonschema:"ID of the route"`
	routeInput
}

type apiRequest struct {
	Method string            `json:"method" jsonschema:"GET, POST, PUT, PATCH or DELETE"`
	Path   string            `json:"path" jsonschema:"path under /api/, e.g. /api/apps/ID/health-check"`
	Query  map[string]string `json:"query,omitempty" jsonschema:"query parameters"`
	Body   map[string]any    `json:"body,omitempty" jsonschema:"JSON body"`
}

// tools is the catalog, in the order a client lists them.
var tools = []toolDef{
	tool[noInput]{name: "whoami", title: "Who am I", kind: kindRead,
		description: "The account this connection acts as, with its role (owner, admin, maintainer or viewer) and whether it sees every project.",
		build:       func(noInput) (Request, error) { return get("/api/auth/me") }},
	tool[searchInput]{name: "search", title: "Search", kind: kindRead,
		description: "Find projects, apps, databases and domains by name. Answers their IDs.",
		build: func(in searchInput) (Request, error) {
			return Request{Method: http.MethodGet, Path: "/api/search", Query: url.Values{"q": {in.Query}}}, nil
		}},

	// Projects.
	tool[noInput]{name: "list_projects", title: "List projects", kind: kindRead,
		description: "Every project with its apps and databases summarised.",
		build:       func(noInput) (Request, error) { return get("/api/projects") }},
	tool[projectID]{name: "get_project", title: "Get project", kind: kindRead,
		description: "One project.",
		build:       func(in projectID) (Request, error) { return get("/api/projects/%s", in.ProjectID) }},
	tool[projectInput]{name: "create_project", title: "Create project", kind: kindWrite,
		description: "Create a project to hold apps and databases.",
		build: func(in projectInput) (Request, error) {
			return send(http.MethodPost, in, "/api/projects")
		}},
	tool[projectUpdate]{name: "update_project", title: "Update project", kind: kindWrite, idempotent: true,
		description: "Rename a project or change its description.",
		build: func(in projectUpdate) (Request, error) {
			return send(http.MethodPatch, map[string]any{"name": in.Name, "description": in.Description}, "/api/projects/%s", in.ProjectID)
		}},
	tool[projectID]{name: "get_project_environment", title: "Get project variables", kind: kindRead,
		description: "Variables shared by the apps of a project.",
		build:       func(in projectID) (Request, error) { return get("/api/projects/%s/environment", in.ProjectID) }},
	tool[projectEnv]{name: "set_project_environment", title: "Set project variables", kind: kindWrite, idempotent: true,
		description: "Replace the variables shared by the apps of a project. Running apps get them on their next deploy.",
		build: func(in projectEnv) (Request, error) {
			if in.Environment == nil {
				in.Environment = map[string]string{}
			}
			return send(http.MethodPut, map[string]any{"environment": in.Environment, "inherit": in.Inherit}, "/api/projects/%s/environment", in.ProjectID)
		}},
	tool[projectID]{name: "delete_project", title: "Delete project", kind: kindDelete,
		description: "Delete an empty project. Its apps and databases must be deleted first.",
		build: func(in projectID) (Request, error) {
			return send(http.MethodDelete, nil, "/api/projects/%s", in.ProjectID)
		}},

	// Apps.
	tool[projectID]{name: "list_apps", title: "List apps", kind: kindRead,
		description: "The apps of a project with their settings and whether they run.",
		build:       func(in projectID) (Request, error) { return get("/api/projects/%s/apps", in.ProjectID) }},
	tool[appID]{name: "get_app", title: "Get app", kind: kindRead,
		description: "One app: settings, runtime state, health, and needs_redeploy when its settings changed since the running deployment. Secret variable values are never returned.",
		build:       func(in appID) (Request, error) { return get("/api/apps/%s", in.AppID) }},
	tool[noInput]{name: "list_app_problems", title: "List app problems", kind: kindRead,
		description: "Apps that are unhealthy, crashed or failed their last deployment.",
		build:       func(noInput) (Request, error) { return get("/api/apps/problems") }},
	tool[appCreate]{name: "create_app", title: "Create app", kind: kindWrite,
		description: "Create an app from an image (source_type image, image) or a Git repository (source_type git, git_repository, git_branch). It is not deployed: call deploy_app next.",
		build: func(in appCreate) (Request, error) {
			return send(http.MethodPost, in.appSettings, "/api/projects/%s/apps", in.ProjectID)
		}},
	tool[noInput]{name: "list_templates", title: "List templates", kind: kindRead,
		description: "Ready-made apps (WordPress, n8n, Grafana…) that create_app_from_template can add to a project.",
		build:       func(noInput) (Request, error) { return get("/api/templates") }},
	tool[templateCreate]{name: "create_app_from_template", title: "Create app from template", kind: kindWrite,
		description: "Add a template's apps to a project, with their volumes, variables and generated passwords. They are not deployed.",
		build: func(in templateCreate) (Request, error) {
			return send(http.MethodPost, map[string]string{"name": in.Name}, "/api/projects/%s/templates/%s", in.ProjectID, in.Template)
		}},
	tool[appUpdate]{name: "update_app", title: "Update app", kind: kindWrite, idempotent: true,
		description: "Change an app's settings; only the fields sent change. They take effect on the next deploy_app.",
		build: func(in appUpdate) (Request, error) {
			return send(http.MethodPatch, in.appSettings, "/api/apps/%s", in.AppID)
		}},
	tool[appID]{name: "deploy_app", title: "Deploy app", kind: kindWrite,
		description: "Build (Git apps) or pull the image and start a new deployment with the current settings. Answers at once; follow it with get_deployment.",
		build:       func(in appID) (Request, error) { return send(http.MethodPost, nil, "/api/apps/%s/deploy", in.AppID) }},
	tool[appAction]{name: "app_action", title: "Start, stop or restart app", kind: kindWrite, idempotent: true,
		description: "Start, stop or restart the app's running deployment.",
		build: func(in appAction) (Request, error) {
			if !oneOf(in.Action, "start", "stop", "restart") {
				return Request{}, errors.New("action must be start, stop or restart")
			}
			return send(http.MethodPost, nil, "/api/apps/%s/"+in.Action, in.AppID)
		}},
	tool[appLogs]{name: "get_app_logs", title: "Get app logs", kind: kindRead,
		description: "The last lines the app's running container printed.",
		build: func(in appLogs) (Request, error) {
			tail := in.Tail
			if tail == 0 {
				tail = 200
			}
			req, err := get("/api/apps/%s/logs/stream", in.AppID)
			req.Query = url.Values{"tail": {strconv.Itoa(tail)}}
			if in.Process != "" {
				req.Query.Set("process", in.Process)
			}
			req.Stream = 2 * time.Second
			return req, err
		},
		render: func(_ appLogs, res Response) *mcp.CallToolResult { return renderLogStream(res) }},
	tool[metricsInput]{name: "get_app_metrics", title: "Get app metrics", kind: kindRead,
		description: "CPU, memory, network and disk use of an app over time.",
		build: func(in metricsInput) (Request, error) {
			req, err := get("/api/apps/%s/metrics", in.AppID)
			if in.Range != "" {
				req.Query = url.Values{"range": {in.Range}}
			}
			return req, err
		}},
	tool[appID]{name: "delete_app", title: "Delete app", kind: kindDelete,
		description: "Delete an app, its containers and its routes. Its volumes are kept.",
		build:       func(in appID) (Request, error) { return send(http.MethodDelete, nil, "/api/apps/%s", in.AppID) }},

	// Deployments.
	tool[appID]{name: "list_deployments", title: "List deployments", kind: kindRead,
		description: "An app's deployments, newest first, with their status.",
		build:       func(in appID) (Request, error) { return get("/api/apps/%s/deployments", in.AppID) }},
	tool[deploymentID]{name: "get_deployment", title: "Get deployment", kind: kindRead,
		description: "One deployment and its status: queued, building, deploying, running, failed, cancelled or replaced.",
		build:       func(in deploymentID) (Request, error) { return get("/api/deployments/%s", in.DeploymentID) }},
	tool[deploymentLog]{name: "get_deployment_log", title: "Get deployment log", kind: kindRead,
		description: "The build and deploy log of a deployment: read it when one failed.",
		build: func(in deploymentLog) (Request, error) {
			return get("/api/deployments/%s/log", in.DeploymentID)
		},
		render: func(in deploymentLog, res Response) *mcp.CallToolResult {
			tail := in.Tail
			if tail <= 0 {
				tail = 300
			}
			return text(tailLines(res.Body, tail))
		}},
	tool[deploymentID]{name: "cancel_deployment", title: "Cancel deployment", kind: kindWrite, idempotent: true,
		description: "Stop a deployment that is still building or starting.",
		build: func(in deploymentID) (Request, error) {
			return send(http.MethodPost, nil, "/api/deployments/%s/cancel", in.DeploymentID)
		}},
	tool[deploymentID]{name: "rollback_deployment", title: "Roll back to deployment", kind: kindWrite,
		description: "Deploy again the image an earlier deployment ran, without building.",
		build: func(in deploymentID) (Request, error) {
			return send(http.MethodPost, nil, "/api/deployments/%s/rollback", in.DeploymentID)
		}},

	// Databases.
	tool[noInput]{name: "list_databases", title: "List databases", kind: kindRead,
		description: "Every database instance with its engine, project and state.",
		build:       func(noInput) (Request, error) { return get("/api/databases") }},
	tool[noInput]{name: "list_database_engines", title: "List database engines", kind: kindRead,
		description: "Engines and versions create_database accepts.",
		build:       func(noInput) (Request, error) { return get("/api/database-engines") }},
	tool[databaseID]{name: "get_database", title: "Get database", kind: kindRead,
		description: "One database instance. Credentials are not returned here: the user reads them in the panel.",
		build:       func(in databaseID) (Request, error) { return get("/api/databases/%s", in.DatabaseID) }},
	tool[databaseID]{name: "get_database_logs", title: "Get database logs", kind: kindRead,
		description: "The last lines the database container printed.",
		build:       func(in databaseID) (Request, error) { return get("/api/databases/%s/logs", in.DatabaseID) }},
	tool[databaseID]{name: "list_database_backups", title: "List database backups", kind: kindRead,
		description: "Backups of a database instance.",
		build:       func(in databaseID) (Request, error) { return get("/api/databases/%s/backups", in.DatabaseID) }},
	tool[databaseCreate]{name: "create_database", title: "Create database", kind: kindWrite,
		description: "Create a database instance in a project. Answers at once; get_database shows when it is ready.",
		build: func(in databaseCreate) (Request, error) {
			return send(http.MethodPost, in, "/api/databases")
		}},
	tool[databaseAction]{name: "database_action", title: "Start, stop or restart database", kind: kindWrite, idempotent: true,
		description: "Start, stop or restart a database instance.",
		build: func(in databaseAction) (Request, error) {
			if !oneOf(in.Action, "start", "stop", "restart") {
				return Request{}, errors.New("action must be start, stop or restart")
			}
			return send(http.MethodPost, nil, "/api/databases/%s/"+in.Action, in.DatabaseID)
		}},
	tool[databaseID]{name: "delete_database", title: "Delete database", kind: kindDelete,
		description: "Delete a database instance and its data. Its backups are kept.",
		build: func(in databaseID) (Request, error) {
			return send(http.MethodDelete, nil, "/api/databases/%s", in.DatabaseID)
		}},

	// Routes.
	tool[noInput]{name: "list_routes", title: "List routes", kind: kindRead,
		description: "Every domain and path routed to an app, with its HTTPS state.",
		build:       func(noInput) (Request, error) { return get("/api/routes") }},
	tool[appID]{name: "get_app_routes", title: "Get app routes", kind: kindRead,
		description: "The domains and paths that reach one app.",
		build:       func(in appID) (Request, error) { return get("/api/apps/%s/routes", in.AppID) }},
	tool[routeInput]{name: "create_route", title: "Create route", kind: kindWrite,
		description: "Send a domain (and optionally a path) to an app, with HTTPS. The domain's DNS must point at the server.",
		build:       func(in routeInput) (Request, error) { return send(http.MethodPost, in, "/api/routes") }},
	tool[routeUpdate]{name: "update_route", title: "Update route", kind: kindWrite, idempotent: true,
		description: "Change a route's domain, path or app.",
		build: func(in routeUpdate) (Request, error) {
			return send(http.MethodPatch, in.routeInput, "/api/routes/%s", in.RouteID)
		}},
	tool[routeID]{name: "delete_route", title: "Delete route", kind: kindDelete,
		description: "Remove a route.",
		build:       func(in routeID) (Request, error) { return send(http.MethodDelete, nil, "/api/routes/%s", in.RouteID) }},

	// Server.
	tool[activityInput]{name: "list_activity", title: "List activity", kind: kindRead,
		description: "The latest events of the audit log: who deployed, changed or deleted what, and when.",
		build: func(in activityInput) (Request, error) {
			req, err := get("/api/events")
			if in.Limit > 0 {
				req.Query = url.Values{"limit": {strconv.Itoa(in.Limit)}}
			}
			return req, err
		}},
	tool[noInput]{name: "get_host_metrics", title: "Get server metrics", kind: kindRead,
		description: "CPU, memory, disk and load of the server.",
		build:       func(noInput) (Request, error) { return get("/api/host/metrics") }},
	tool[noInput]{name: "get_docker_metrics", title: "Get Docker metrics", kind: kindRead,
		description: "Containers, images and volumes on the server and the space they use.",
		build:       func(noInput) (Request, error) { return get("/api/docker/metrics") }},

	tool[apiRequest]{name: "api_request", title: "Call the HTTP API", kind: kindAny,
		description: "Call any endpoint of the panel's HTTP API (paths under /api/) when no other tool covers it, " +
			"e.g. health checks, deploy hooks, registries, Git connections, notifications, alert rules. " +
			"The same permissions apply: endpoints that need a browser session answer session_required.",
		build: buildAPIRequest},
}

func buildAPIRequest(in apiRequest) (Request, error) {
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if !oneOf(method, http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete) {
		return Request{}, errors.New("method must be GET, POST, PUT, PATCH or DELETE")
	}
	u, err := url.Parse(in.Path)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/api/") || strings.Contains(u.Path, "..") {
		return Request{}, errors.New("path must be an API path such as /api/projects")
	}
	req := Request{Method: method, Path: u.Path, Query: u.Query()}
	for k, v := range in.Query {
		req.Query.Set(k, v)
	}
	if in.Body != nil {
		req.Body = in.Body
	}
	return req, nil
}

// renderLogStream turns the "log" events of a log stream into lines of text.
func renderLogStream(res Response) *mcp.CallToolResult {
	var b strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(res.Body))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	event := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && event == "log":
			var l struct{ Stream, Time, Text string }
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &l) == nil {
				fmt.Fprintf(&b, "%s %s\n", l.Time, l.Text)
			}
		case line == "":
			event = ""
		}
	}
	if b.Len() == 0 {
		return text("(no output)")
	}
	return text(clip(b.String()))
}

// tailLines keeps the last n lines of a plain-text answer.
func tailLines(body []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{fmt.Sprintf("… (%d earlier lines left out)", len(lines)-n)}, lines[len(lines)-n:]...)
	}
	return clip(strings.Join(lines, "\n"))
}

func oneOf(v string, options ...string) bool {
	for _, o := range options {
		if v == o {
			return true
		}
	}
	return false
}
