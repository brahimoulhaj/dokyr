package dokploy

import (
	"maps"
	"path"
	"slices"
	"strings"

	"panel/internal/brand"
	"panel/internal/compose"
	"panel/internal/store"
)

// composeRoot is where Dokploy keeps the files of its Compose stacks on the server.
const composeRoot = "/etc/dokploy/compose"

// Compose is a Dokploy Compose stack from GET /api/compose.one. Each of its services
// becomes an app.
type Compose struct {
	ComposeID     string   `json:"composeId"`
	Name          string   `json:"name"`
	AppName       string   `json:"appName"` // the Compose project, or the Swarm stack
	Env           string   `json:"env,omitempty"`
	SourceType    string   `json:"sourceType,omitempty"`  // raw, or the Git provider the file comes from
	ComposeType   string   `json:"composeType,omitempty"` // docker-compose or stack
	ComposePath   string   `json:"composePath,omitempty"`
	ComposeFile   string   `json:"composeFile,omitempty"` // the file itself when sourceType is raw
	Command       string   `json:"command,omitempty"`     // replaces Dokploy's own deploy command
	CreateEnvFile *bool    `json:"createEnvFile,omitempty"`
	Randomize     bool     `json:"randomize,omitempty"`
	Isolated      bool     `json:"isolatedDeployment,omitempty"`
	ServerID      string   `json:"serverId,omitempty"` // another server Dokploy deploys to
	Mounts        []Mount  `json:"mounts,omitempty"`
	Domains       []Domain `json:"domains,omitempty"`

	// Converted is the file as Dokploy deploys it, filled by Fetch: read from the Git
	// checkout, with Dokploy's own renaming of services and volumes.
	Converted string `json:"convertedCompose,omitempty"`
	convErr   error
	only      []string // the services to convert, by source; none means all
}

func (c Compose) label() string { return firstNonEmpty(c.Name, c.AppName, c.ComposeID) }

// file is the Compose file to convert, or why there is none.
func (c Compose) file() (text, problem string) {
	if s := strings.TrimSpace(c.Converted); s != "" && s != "null" {
		return c.Converted, ""
	}
	raw := c.SourceType == "" || c.SourceType == "raw"
	if raw && !c.Randomize && !c.Isolated && strings.TrimSpace(c.ComposeFile) != "" {
		return c.ComposeFile, ""
	}
	if c.convErr != nil {
		return "", c.convErr.Error()
	}
	if raw {
		return "", "the stack has no Compose file"
	}
	return "", "Dokploy has no copy of its repository. Deploy the stack once in Dokploy, then list the services again"
}

// serviceSource names one service of a stack across imports.
func serviceSource(stack, service string) string { return stack + ":service:" + service }

func stackSource(c Compose, project string) (string, error) {
	return sourceOf("compose", c.ComposeID, c.AppName, project, c.Name)
}

func onlyStacks(list []Compose, sources []string) []Compose {
	var out []Compose
	for _, c := range list {
		source, err := stackSource(c, "")
		if err != nil {
			continue
		}
		c.only = nil
		for _, s := range sources {
			if strings.HasPrefix(s, serviceSource(source, "")) {
				c.only = append(c.only, s)
			}
		}
		if len(c.only) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// convertStack makes an app of each service of a stack. A stack whose file cannot be read
// is a note: the rest of the import goes on.
func convertStack(projectName, source string, c Compose, projEnv, envVars map[string]string, names *namer, notes *[]Note) []App {
	label := c.label()
	file, problem := c.file()
	project := strings.TrimSpace(c.AppName)
	if problem == "" && project == "" {
		problem = "it has no appName, which its volumes are named after"
	}
	if problem != "" {
		note(notes, label, compose.Skipped, "Compose stack not imported: %s.", strings.TrimSuffix(problem, "."))
		return nil
	}
	if c.ServerID != "" {
		note(notes, label, compose.Check, "this stack runs on another server of Dokploy. Its volumes and folders are there, not on this one.")
	}
	if strings.TrimSpace(c.Command) != "" {
		note(notes, label, compose.Check, "this stack has a deploy command of its own. Check that its volumes are named %s_<volume>.", project)
	}

	root := path.Join(composeRoot, project)
	dir := path.Dir(path.Join(root, "code", firstNonEmpty(c.ComposePath, "docker-compose.yml")))
	st := compose.Stack{
		Project: project,
		Vars:    map[string]string{"APP_NAME": project, "COMPOSE_PROJECT_NAME": project},
		Dir:     dir,
		Files:   map[string]string{},
		Network: "dokploy-network",
	}
	if c.CreateEnvFile == nil || *c.CreateEnvFile {
		st.EnvFile = path.Join(dir, ".env")
	}
	applyEnv(label, c.Env, projEnv, envVars, st.Vars, notes)
	for _, m := range c.Mounts {
		if strings.EqualFold(m.Type, "file") && strings.TrimSpace(m.FilePath) != "" {
			// Dokploy starts the stack from its code folder once it has files of its own.
			st.Dir = path.Join(root, "code")
			st.Files[path.Join(root, "files", strings.TrimSpace(m.FilePath))] = m.Content
		}
	}

	hosts, taken := map[string]string{}, map[string]bool{}
	st.Name = func(service string, alone bool) string {
		raw := slug(label) + "-" + slug(service)
		if alone || slug(service) == slug(label) {
			raw = slug(label)
		}
		// Every service of the stack may name this one. Service names repeat between
		// stacks, so the project's network knows each by a name with the stack in it.
		host := slug(project + "-" + service)
		if strings.HasPrefix(host, brand.Slug+"-") {
			host = "stack-" + host
		}
		if len(host) > 60 {
			host = strings.TrimRight(host[:60], "-")
		}
		for taken[host] {
			host += "x"
		}
		taken[host], hosts[service] = true, host
		return names.name(serviceSource(source, service), raw, service, notes)
	}
	st.Host = func(service string) string { return hosts[service] }

	before := len(*notes)
	res, err := compose.ConvertStack([]byte(file), st)
	if err != nil {
		*notes = (*notes)[:before]
		note(notes, label, compose.Skipped, "Compose stack not imported: %s.", err)
		return nil
	}
	*notes = append(*notes, res.Notes...)

	var out []App
	dropped := map[string]bool{}
	for i, in := range res.Apps {
		service := res.Services[i]
		in.ImportSource = serviceSource(source, service)
		in.Aliases = []string{hosts[service]}
		// The names Docker knows the container by are unique on the server: other apps may
		// use them. The service's own name is not, and is left to the note.
		for _, name := range []string{res.Containers[service], project + "-" + service + "-1"} {
			if name = strings.ToLower(name); aliasRe.MatchString(name) && !slices.Contains(in.Aliases, name) &&
				name != brand.Slug && !strings.HasPrefix(name, brand.Slug+"-") {
				in.Aliases = append(in.Aliases, name)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(in.Environment)) {
			if !store.ValidEnvName(key) {
				note(notes, in.Name, compose.Skipped, "environment variable %q: names may only have letters, digits, underscores, dots and dashes, and start with a letter or an underscore.", key)
				delete(in.Environment, key)
			}
		}

		var domains []Domain
		for _, d := range c.Domains {
			if d.ServiceName != service {
				continue
			}
			if d.Enabled != nil && !*d.Enabled {
				note(notes, in.Name, compose.Skipped, "domain %s is turned off in Dokploy.", d.Host)
				continue
			}
			if p := strings.TrimSpace(d.InternalPath); p != "" && p != "/" {
				note(notes, in.Name, compose.Skipped, "domain %s adds %s before the path. Set this in the app itself.", d.Host, p)
			}
			domains = append(domains, d)
		}
		for _, d := range domains {
			if d.Port > 0 && d.Port <= 65535 {
				in.Port = d.Port
				break
			}
		}
		routes := convertDomains(in.Name, in.Port, domains, notes)
		if len(routes) == 0 && res.Shared[service] {
			note(notes, in.Name, compose.Check, "apps outside the stack that reach it as %s must use %s instead.", service, hosts[service])
		}

		stop := project // what docker compose -p takes
		if c.ComposeType == "stack" {
			stop = project + "_" + service
		}
		app := App{
			ProjectName: projectName,
			Kind:        "compose",
			Input:       in,
			Web:         len(routes) > 0,
			Service:     stop,
			Source:      in.ImportSource,
			Routes:      routes,
			Redirects:   []HostRedirect{},
		}
		if len(c.only) > 0 && !slices.Contains(c.only, app.Source) {
			dropped[in.Name] = true // converted all the same: the others refer to it
			continue
		}
		out = append(out, app)
	}
	for _, d := range c.Domains {
		if _, ok := hosts[d.ServiceName]; !ok && strings.TrimSpace(d.Host) != "" {
			note(notes, label, compose.Skipped, "domain %s names the service %q, which the Compose file does not have.", d.Host, d.ServiceName)
		}
	}
	if len(dropped) > 0 {
		*notes = append((*notes)[:before:before], slices.DeleteFunc(slices.Clone((*notes)[before:]), func(n Note) bool { return dropped[n.App] })...)
	}
	return out
}

// convertDomains makes a route of each domain of an app that listens on port.
func convertDomains(app string, port int, domains []Domain, notes *[]Note) []Route {
	routes := []Route{}
	for _, d := range domains {
		host := strings.ToLower(strings.TrimSpace(d.Host))
		if host == "" {
			continue
		}
		p := strings.TrimSpace(d.Path)
		if p == "" {
			p = "/"
		}
		tlsMode := store.TLSAuto
		if !d.HTTPS {
			tlsMode = store.TLSHTTPOnly
		}
		routes = append(routes, Route{
			Hostname:    host,
			Path:        p,
			StripPrefix: d.StripPath,
			TLSMode:     tlsMode,
		})
		if d.Port > 0 && d.Port != port {
			note(notes, app, compose.Check, "domain %s targeted port %d, while the app uses port %d; verify the app port.", host, d.Port, port)
		}
	}
	return routes
}
