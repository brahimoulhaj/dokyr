// Package caprover converts the apps of a CapRover server (its config-captain.json) into
// apps of the panel, so they can move without losing their data or their names:
//
//   - each app keeps the image it runs now, its variables, ports and instance settings;
//   - its volumes are CapRover's own Docker volumes (captain--<name>), reused in place;
//   - it answers to srv-captain--<name> on the shared network as well, so the variables
//     that point at another app keep working;
//   - its domains, and <name>.<root domain>, become routes.
//
// What an app cannot express is left out and reported as a Note.
package caprover

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"panel/internal/compose"
	"panel/internal/store"
)

// Note is one difference between CapRover's app and the panel's (see compose.Note).
type Note = compose.Note

// Prefixes CapRover gives the Docker objects of an app.
const (
	ServicePrefix = "srv-captain--" // swarm service and its name on the overlay network
	VolumePrefix  = "captain--"     // named volume
)

// MaxApps bounds one import.
const MaxApps = 100

// App is one CapRover app as the panel makes it.
type App struct {
	Input   store.AppInput
	Web     bool     // reached through the proxy; false = a database, a worker
	Domains []string // hostnames to route to it, the default one first
	Service string   // CapRover's swarm service, srv-captain--<name>
}

// Result is what a CapRover config becomes.
type Result struct {
	RootDomain string
	Apps       []App // by name
	Notes      []Note
}

type config struct {
	CustomDomain   string                   `json:"customDomain"`
	AppDefinitions map[string]appDefinition `json:"appDefinitions"`
}

type appDefinition struct {
	DeployedVersion int `json:"deployedVersion"`
	Versions        []struct {
		Version           int    `json:"version"`
		DeployedImageName string `json:"deployedImageName"`
	} `json:"versions"`
	EnvVars []struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	} `json:"envVars"`
	Volumes []struct {
		ContainerPath string `json:"containerPath"`
		VolumeName    string `json:"volumeName"`
		HostPath      string `json:"hostPath"`
	} `json:"volumes"`
	Ports []struct {
		ContainerPort int    `json:"containerPort"`
		HostPort      int    `json:"hostPort"`
		Protocol      string `json:"protocol"`
	} `json:"ports"`
	InstanceCount     int  `json:"instanceCount"`
	NotExposeAsWebApp bool `json:"notExposeAsWebApp"`
	ContainerHTTPPort int  `json:"containerHttpPort"`
	CustomDomain      []struct {
		PublicDomain string `json:"publicDomain"`
	} `json:"customDomain"`
	HTTPAuth              any    `json:"httpAuth"`
	RedirectDomain        string `json:"redirectDomain"`
	PreDeployFunction     string `json:"preDeployFunction"`
	ServiceUpdateOverride string `json:"serviceUpdateOverride"`
	NodeID                string `json:"nodeId"`
}

var (
	appName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	envKey  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

// Convert reads config-captain.json. The error is for a file nothing can be made from.
func Convert(raw []byte) (Result, error) {
	var c config
	if err := json.Unmarshal(raw, &c); err != nil {
		return Result{}, fmt.Errorf("not a CapRover config (config-captain.json): %w", err)
	}
	if len(c.AppDefinitions) == 0 {
		return Result{}, errors.New("the config has no apps (appDefinitions is empty)")
	}
	if len(c.AppDefinitions) > MaxApps {
		return Result{}, fmt.Errorf("the config has %d apps; at most %d move at once", len(c.AppDefinitions), MaxApps)
	}
	res := Result{RootDomain: strings.ToLower(strings.TrimSpace(c.CustomDomain))}
	names := make([]string, 0, len(c.AppDefinitions))
	for name := range c.AppDefinitions {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		app, ok := convertApp(name, c.AppDefinitions[name], res.RootDomain, &res.Notes)
		if ok {
			res.Apps = append(res.Apps, app)
		}
	}
	if len(res.Apps) == 0 {
		return res, errors.New("no app of the config runs an image")
	}
	return res, nil
}

func note(notes *[]Note, app, kind, format string, args ...any) {
	*notes = append(*notes, Note{App: app, Kind: kind, Text: fmt.Sprintf(format, args...)})
}

func convertApp(name string, d appDefinition, root string, notes *[]Note) (App, bool) {
	if !appName.MatchString(name) {
		note(notes, name, compose.Skipped, "the name is not a valid app name (1 to 40 lowercase letters, digits or dashes).")
		return App{}, false
	}
	image := ""
	for _, v := range d.Versions {
		if v.Version == d.DeployedVersion {
			image = strings.TrimSpace(v.DeployedImageName)
		}
	}
	if image == "" {
		note(notes, name, compose.Skipped, "never deployed on CapRover: nothing runs to move.")
		return App{}, false
	}
	if strings.HasPrefix(image, "caprover/caprover-placeholder-app") {
		note(notes, name, compose.Skipped, "runs CapRover's placeholder: nothing to move.")
		return App{}, false
	}
	port := d.ContainerHTTPPort
	if port == 0 {
		port = 80
	}
	in := store.AppInput{
		Name: name, SourceType: store.SourceImage, Image: image, Port: port,
		Environment: map[string]string{}, Mounts: []store.AppMount{},
		Aliases: []string{ServicePrefix + name},
	}
	if strings.HasPrefix(path.Base(image), "img-"+VolumePrefix) {
		note(notes, name, compose.Check, "the image %s was built by CapRover: the copy on the server is deployed. Connect the app's repository to build it here.", image)
	}
	for _, e := range d.EnvVars {
		key := strings.TrimSpace(e.Key)
		if !envKey.MatchString(key) {
			note(notes, name, compose.Skipped, "the variable %q: not a valid name.", e.Key)
			continue
		}
		var value string
		switch v := e.Value.(type) {
		case nil:
		case string:
			value = v
		default:
			b, _ := json.Marshal(v)
			value = string(b)
		}
		in.Environment[key] = value
		if strings.Contains(value, ServicePrefix) {
			note(notes, name, compose.Linked, "%s names another app as %s…: the app answers to that name here too.", key, ServicePrefix)
		}
	}
	for _, v := range d.Volumes {
		target := strings.TrimSpace(v.ContainerPath)
		switch {
		case target == "" || !path.IsAbs(target):
			note(notes, name, compose.Skipped, "a volume without an absolute container path.")
		case v.HostPath != "":
			in.Mounts = append(in.Mounts, store.AppMount{Type: "bind", Source: v.HostPath, Target: target})
		case v.VolumeName != "":
			in.Mounts = append(in.Mounts, store.AppMount{Type: "volume", Source: VolumePrefix + v.VolumeName, Target: target})
		}
	}
	for _, p := range d.Ports {
		proto := strings.ToLower(strings.TrimSpace(p.Protocol))
		if proto == "" {
			proto = "tcp"
		}
		in.Ports = append(in.Ports, store.AppPort{HostPort: p.HostPort, ContainerPort: p.ContainerPort, Protocol: proto})
	}
	if d.InstanceCount > 1 {
		note(notes, name, compose.Check, "ran %d instances on CapRover; it runs one here.", d.InstanceCount)
	}
	if d.InstanceCount == 0 && d.DeployedVersion > 0 {
		note(notes, name, compose.Check, "was scaled to 0 instances on CapRover.")
	}
	if d.HTTPAuth != nil {
		note(notes, name, compose.Skipped, "HTTP basic auth: set it up in the app.")
	}
	if d.RedirectDomain != "" {
		note(notes, name, compose.Skipped, "the redirect to %s: add a redirect.", d.RedirectDomain)
	}
	if d.PreDeployFunction != "" || d.ServiceUpdateOverride != "" {
		note(notes, name, compose.Skipped, "the pre-deploy script and service override (limits, command): set them in the app.")
	}
	app := App{Input: in, Web: !d.NotExposeAsWebApp, Service: ServicePrefix + name}
	if app.Web && isDatabase(image) {
		app.Web = false // CapRover marks every app web by default: a database has no site
		note(notes, name, compose.Check, "a database: not routed (CapRover had it as a web app).")
	}
	if app.Web {
		if root != "" {
			app.Domains = append(app.Domains, name+"."+root)
		}
		for _, cd := range d.CustomDomain {
			if h := strings.ToLower(strings.TrimSpace(cd.PublicDomain)); h != "" {
				app.Domains = append(app.Domains, h)
			}
		}
	}
	return app, true
}

// databases are images that never serve HTTP, by repository name.
var databases = []string{"postgres", "pgvector", "postgis", "mysql", "mariadb", "mongo", "redis", "valkey", "keydb", "memcached"}

func isDatabase(image string) bool {
	repo := path.Base(image)
	repo, _, _ = strings.Cut(repo, ":")
	repo, _, _ = strings.Cut(repo, "@")
	for _, db := range databases {
		if repo == db || strings.HasPrefix(repo, db+"-") {
			return true
		}
	}
	return false
}
