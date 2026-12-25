package compose

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"panel/internal/store"
)

// Stack is a Compose project that runs on this server already. Its apps take over what it
// has: the volumes under the names Docker gave them, the folders its paths start from, the
// values of its variables and the ports it publishes.
type Stack struct {
	Project string            // the Compose project: the volume data is Docker's Project_data
	Vars    map[string]string // the values of ${VAR}; a value may refer to another variable
	Dir     string            // the folder on the server relative paths start from
	EnvFile string            // the file on the server that holds Vars; "" when there is none
	Files   map[string]string // files on the server whose content is known
	Network string            // the network it shares with apps outside the stack
	// Name gives a service its app name; alone says it is the only one.
	Name func(service string, alone bool) string
	// Host is the hostname the service's app answers on.
	Host func(service string) string
}

// ConvertStack reads the Compose file of a stack as Convert does. A service that cannot
// become an app is a Note, and the others are still converted.
func ConvertStack(file []byte, s Stack) (Result, error) {
	vars := make(map[string]string, len(s.Vars))
	for k, v := range s.Vars {
		vars[k] = strings.ReplaceAll(fillBraced(v, s.Vars, nil), "\x00", "$")
	}
	s.Vars = vars
	return convert(file, &s)
}

// maxNodes bounds a file whose aliases repeat each other.
const maxNodes = 100_000

var (
	// The innermost ${VAR}, ${VAR:-default}, ${VAR:?error} or ${VAR:+value}.
	bracedVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?+])([^{}]*))?\}`)
	bareVar   = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`)
	// What a URL has between :// and its path: user, password, hosts and ports.
	authority = regexp.MustCompile(`://[^/\s?#"'\\]+`)
	// Variables that hold a hostname, by their name.
	hostKey = regexp.MustCompile(`(?i)HOST|URL|URI|ADDR|SERVER|ENDPOINT|DSN|NODE|BROKER|PEER|UPSTREAM|ORIGIN|PROXY`)
	// The router a Traefik label is about.
	traefikRouter = regexp.MustCompile(`^traefik\.(?:http|tcp|udp)\.routers\.([^.]+)\.rule`)
)

// fillBraced replaces ${VAR} by its value. A $ that comes from a value is written \x00, so
// that nothing reads it as another variable. missing hears of those without a value.
func fillBraced(value string, vars map[string]string, missing func(string)) string {
	for range 10 { // one level of ${A:-${B:-c}} at a time
		next := bracedVar.ReplaceAllStringFunc(value, func(ref string) string {
			m := bracedVar.FindStringSubmatch(ref)
			v, set := vars[m[1]]
			if strings.HasPrefix(m[2], ":") {
				set = set && v != ""
			}
			switch {
			case strings.HasSuffix(m[2], "+"):
				if set {
					return m[3]
				}
				return ""
			case !set && strings.HasSuffix(m[2], "-"):
				return m[3]
			case !set && missing != nil:
				missing(m[1])
			}
			return strings.ReplaceAll(v, "$", "\x00")
		})
		if next == value {
			break
		}
		value = next
	}
	return value
}

func fill(value string, vars map[string]string, missing func(string)) string {
	value = fillBraced(strings.ReplaceAll(value, "$$", "\x00"), vars, missing)
	value = bareVar.ReplaceAllStringFunc(value, func(ref string) string {
		v, set := vars[ref[1:]]
		if !set {
			missing(ref[1:])
		}
		return strings.ReplaceAll(v, "$", "\x00")
	})
	return strings.ReplaceAll(value, "\x00", "$")
}

// expander copies a part of the file as Compose sees it: aliases and merge keys resolved,
// variables filled in.
type expander struct {
	vars    map[string]string
	missing func(name string)
	left    int // nodes it may still make
}

func (e *expander) node(n *yaml.Node) (*yaml.Node, error) {
	if e.left--; e.left < 0 {
		return nil, errors.New("the file is too large once its aliases are resolved")
	}
	switch n.Kind {
	case yaml.AliasNode:
		return e.node(n.Alias)
	case yaml.MappingNode:
		return e.mapping(n)
	}
	out := *n
	out.Anchor = ""
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "$") {
		out.Value = fill(n.Value, e.vars, e.missing)
		if n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
			out.Tag = "" // ${PORT} was text, 3000 is a number
		}
	}
	out.Content = nil
	for _, item := range n.Content {
		c, err := e.node(item)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, c)
	}
	return &out, nil
}

func (e *expander) mapping(n *yaml.Node) (*yaml.Node, error) {
	out := *n
	out.Anchor, out.Content = "", nil
	seen := map[string]bool{}
	var merged []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.Value == "labels" {
			continue // read by labels, and full of the proxy's own $
		}
		v, err := e.node(value)
		if err != nil {
			return nil, err
		}
		if key.Value == "<<" {
			if v.Kind == yaml.SequenceNode {
				merged = append(merged, v.Content...)
			} else {
				merged = append(merged, v)
			}
			continue
		}
		seen[key.Value] = true
		out.Content = append(out.Content, key, v)
	}
	for _, m := range merged {
		if m.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if key := m.Content[i]; !seen[key.Value] {
				seen[key.Value] = true
				out.Content = append(out.Content, key, m.Content[i+1])
			}
		}
	}
	return &out, nil
}

// expand resolves one service of a stack.
func (c *converter) expand(name string, n *yaml.Node) (*yaml.Node, error) {
	told := map[string]bool{}
	e := &expander{vars: c.stack.Vars, left: maxNodes, missing: func(v string) {
		if !told[v] {
			told[v] = true
			c.note(name, Check, "${%s} has no value in the stack. Left empty.", v)
		}
	}}
	return e.node(n)
}

// routers notes the Traefik routes written in the file itself: a stack's own domains are
// read from its settings, these are not.
func (c *converter) routers(name string, service *yaml.Node) {
	var walk func(n *yaml.Node, inside bool, depth int) bool
	walk = func(n *yaml.Node, inside bool, depth int) bool {
		if depth > 4 {
			return false
		}
		if n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		for i, item := range n.Content {
			if inside && item.Kind == yaml.ScalarNode && (n.Kind == yaml.SequenceNode || i%2 == 0) {
				if m := traefikRouter.FindStringSubmatch(item.Value); m != nil && !strings.HasPrefix(m[1], c.stack.Project+"-") {
					return true
				}
			}
			if n.Kind == yaml.MappingNode && i%2 == 1 && (n.Content[i-1].Value == "labels" || n.Content[i-1].Value == "deploy") {
				if walk(item, n.Content[i-1].Value == "labels", depth+1) {
					return true
				}
			}
		}
		return false
	}
	if walk(service, false, 0) {
		c.note(name, Skipped, "Traefik labels written in the Compose file. Add their domains as routes of the app.")
	}
}

// envFiles adds the variables of env_file, which environment then overrides.
func (c *converter) envFiles(name string, keys map[string]yaml.Node, env map[string]string) {
	n, ok := keys["env_file"]
	if !ok {
		return
	}
	items := []*yaml.Node{&n}
	if n.Kind == yaml.SequenceNode {
		items = n.Content
	}
	for _, item := range items {
		file := item.Value
		if item.Kind == yaml.MappingNode {
			var long struct {
				Path string `yaml:"path"`
			}
			_ = item.Decode(&long)
			file = long.Path
		}
		full := file
		if !path.IsAbs(full) {
			full = path.Join(c.stack.Dir, file)
		}
		values := c.stack.Vars
		if full != c.stack.EnvFile || c.stack.EnvFile == "" {
			content, known := c.stack.Files[full]
			if !known {
				c.note(name, Skipped, "env_file %s could not be read. Add its variables in the app.", file)
				continue
			}
			values = ParseEnv(content)
		}
		for _, key := range slices.Sorted(maps.Keys(values)) {
			env[key] = c.hosts(name, key, values[key])
		}
	}
}

// ParseEnv reads the KEY=VALUE lines of a .env file.
func ParseEnv(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// rehost writes host where value names the service as a host. In a URL that is what stands
// between :// and the path, without the user: services, databases and users often share a
// name. Elsewhere it is the service with a port, or also alone when bare is set.
func rehost(value, service, host string, bare bool) string {
	if strings.Contains(value, "://") {
		return authority.ReplaceAllStringFunc(value, func(a string) string {
			at := max(strings.LastIndex(a, "@")+1, len("://"))
			hosts := strings.Split(a[at:], ",")
			for i, h := range hosts {
				if n, port, found := strings.Cut(h, ":"); n == service {
					hosts[i] = host
					if found {
						hosts[i] += ":" + port
					}
				}
			}
			return a[:at] + strings.Join(hosts, ",")
		})
	}
	end := `(:\d)`
	if bare {
		end = `($|[:/,;)\s"'\]])`
	}
	re := regexp.MustCompile(`(^|[@,;=(\s"'\[])` + regexp.QuoteMeta(service) + end)
	for range 2 { // matches that share a separator do not overlap in one pass
		value = re.ReplaceAllString(value, "${1}"+host+"${2}")
	}
	return value
}

// stackHosts points a value at the apps of the services it names. where is the variable, or
// what else holds the value.
func (c *converter) stackHosts(app, where, value string) string {
	for _, service := range slices.Sorted(maps.Keys(c.names)) {
		host := c.stack.Host(service)
		if next := rehost(value, service, host, hostKey.MatchString(where)); next != value {
			c.note(app, Linked, "%s now points at the app %s.", where, c.names[service])
			value = next
		} else if rehost(value, service, host, true) != value {
			c.note(app, Check, "%s contains %s, also the name of a service. If it is a hostname, write %s instead.", where, service, host)
		}
	}
	return value
}

// stackMount is a volume or a path as the stack has it; false when it cannot be kept.
func (c *converter) stackMount(name, source string, m *store.AppMount) bool {
	switch {
	case source == "":
		m.Type, m.Source = "volume", fmt.Sprintf("%s-%s-%s", c.stack.Project, name, strings.Trim(strings.ReplaceAll(m.Target, "/", "-"), "-"))
		c.note(name, Check, "%s has a volume without a name in the stack. It starts empty here.", m.Target)
		return true
	case !strings.ContainsAny(source, "/~") && !strings.HasPrefix(source, "."):
		m.Type, m.Source = "volume", c.stack.Project+"_"+source
		if own, ok := c.external[source]; ok {
			m.Source = own
		}
		return true
	case strings.HasPrefix(source, "~"):
		c.note(name, Skipped, "%s on %s. Mount the folder by its full path in the app.", source, m.Target)
		return false
	}
	full := path.Clean(source)
	if !path.IsAbs(full) {
		full = path.Join(c.stack.Dir, source)
	}
	if content, ok := c.stack.Files[full]; ok {
		m.Type, m.Content = "file", content
		for _, service := range slices.Sorted(maps.Keys(c.names)) {
			if host := c.stack.Host(service); rehost(content, service, host, false) != content {
				c.note(name, Check, "the file %s names the service %s. Write %s there instead.", m.Target, service, host)
			}
		}
		return true
	}
	m.Type, m.Source = "bind", full
	if path.IsAbs(source) {
		c.note(name, Check, "%s comes from %s on the server. That folder must exist.", m.Target, full)
	} else {
		c.note(name, Check, "%s comes from the stack's own folder, %s. Keep it when you remove the stack.", m.Target, full)
	}
	return true
}

func onNetwork(n yaml.Node, name string) bool {
	for i, item := range n.Content {
		if item.Value == name && (n.Kind == yaml.SequenceNode || i%2 == 0) {
			return true
		}
	}
	return false
}

// words is a command or an entrypoint as one line for /bin/sh.
func words(n yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag != "!!null" {
			return strings.TrimSpace(n.Value)
		}
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, w := range n.Content {
			out = append(out, quote(w.Value))
		}
		return strings.Join(out, " ")
	}
	return ""
}

// arguments is a command or an entrypoint whose variables are filled in, as one line for
// /bin/sh that runs the same arguments. Compose splits a command written as text into
// words without a shell: a $ or a * in it, from a password for one, means nothing.
func arguments(n yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return words(n), nil
	}
	split, err := splitWords(n.Value)
	if err != nil {
		return "", err
	}
	for i, w := range split {
		split[i] = quote(w)
	}
	return strings.Join(split, " "), nil
}

// splitWords splits s at its spaces, except those in quotes or after a backslash.
func splitWords(s string) ([]string, error) {
	var out []string
	var word strings.Builder
	var inside rune // the quote it is in
	started, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			if inside == '"' && !strings.ContainsRune("\"\\$`\n", r) {
				word.WriteByte('\\')
			}
			if r != '\n' {
				word.WriteRune(r)
			}
			escaped = false
		case r == '\\' && inside != '\'':
			escaped, started = true, true
		case inside != 0:
			if r == inside {
				inside = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inside, started = r, true
		case strings.ContainsRune(" \t\r\n", r):
			if started {
				out = append(out, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if inside != 0 || escaped {
		return nil, errors.New("a quote or a backslash is not closed")
	}
	if started {
		out = append(out, word.String())
	}
	return out, nil
}

// written is the command of a service as in the file, with its ${VAR}.
func written(service *yaml.Node) string {
	if service.Kind == yaml.AliasNode {
		service = service.Alias
	}
	for i := 0; i+1 < len(service.Content); i += 2 {
		if service.Content[i].Value == "command" {
			n := service.Content[i+1]
			if n.Kind == yaml.AliasNode {
				n = n.Alias
			}
			return words(*n)
		}
	}
	return ""
}

// stackCommand is command with the entrypoint before it. written is the command as in the
// file: the note must not show the value of a variable, which can be a password.
func (c *converter) stackCommand(name string, keys map[string]yaml.Node, written string, in *store.AppInput) {
	command, err := arguments(keys["command"])
	entrypoint, err2 := arguments(keys["entrypoint"])
	if err != nil || err2 != nil {
		c.note(name, Skipped, "command (%s): a quote or a backslash in it is not closed. Write the start command in the app.", written)
		return
	}
	switch {
	case entrypoint != "":
		command = strings.TrimSpace(entrypoint + " " + command)
	case command == "":
		return
	case strings.HasPrefix(command, "-") || strings.HasPrefix(command, "'-"):
		c.note(name, Skipped, "command (%s): arguments only. Write the full start command in the app.", written)
		return
	}
	in.StartCommand = c.stackHosts(name, "the start command", command)
	c.note(name, Check, "command is now the start command. It replaces the image's entrypoint.")
}

// publish keeps the ports the stack publishes on the server.
func (c *converter) publish(name string, keys map[string]yaml.Node, in *store.AppInput) {
	n := keys["ports"]
	if n.Kind != yaml.SequenceNode {
		return
	}
	for _, item := range n.Content {
		var ip, host, container, proto string
		if item.Kind == yaml.MappingNode {
			var long struct {
				Target    string `yaml:"target"`
				Published string `yaml:"published"`
				Protocol  string `yaml:"protocol"`
				HostIP    string `yaml:"host_ip"`
			}
			if item.Decode(&long) != nil {
				c.note(name, Skipped, "a published port could not be read.")
				continue
			}
			ip, host, container, proto = long.HostIP, long.Published, long.Target, long.Protocol
		} else {
			var spec string
			spec, proto, _ = strings.Cut(item.Value, "/")
			i := strings.LastIndex(spec, ":")
			if i < 0 {
				continue // Docker picked a free port: nothing depends on it
			}
			host, container = spec[:i], spec[i+1:]
			if i = strings.LastIndex(host, ":"); i >= 0 {
				ip, host = strings.Trim(host[:i], "[]"), host[i+1:]
			}
		}
		if host == "" {
			continue
		}
		if proto == "" {
			proto = "tcp"
		}
		hosts, ok := portRange(host)
		containers, ok2 := portRange(container)
		if _, err := netip.ParseAddr(ip); !ok || !ok2 || len(hosts) != len(containers) || ip != "" && err != nil || proto != "tcp" && proto != "udp" {
			c.note(name, Skipped, "published port %s:%s. Add it in the app.", host, container)
			continue
		}
		for i := range hosts {
			in.Ports = append(in.Ports, store.AppPort{HostIP: ip, HostPort: hosts[i], ContainerPort: containers[i], Protocol: proto})
		}
	}
}

// portRange reads "3000" or "3000-3005", up to 100 ports.
func portRange(s string) ([]int, bool) {
	from, to, ranged := strings.Cut(strings.TrimSpace(s), "-")
	if !ranged {
		to = from
	}
	a, err := strconv.Atoi(from)
	b, err2 := strconv.Atoi(to)
	if err != nil || err2 != nil || a < 1 || b > 65535 || b < a || b-a >= 100 {
		return nil, false
	}
	var out []int
	for p := a; p <= b; p++ {
		out = append(out, p)
	}
	return out, true
}
