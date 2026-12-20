package api

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"panel/internal/brand"
	"panel/internal/store"
)

// An app is reached through the proxy, by its hostnames. Two settings reach past it, and
// both are an admin's (a platform admin's on a multi-tenant panel): a published port
// listens on the server itself, and an alias can also be resolved by the
// panel and proxy, which participate in multiple networks.

const (
	maxPorts   = 20
	maxAliases = 10
)

var deploymentAlias = regexp.MustCompile(`^(swarm-)?app-[a-z0-9]{26}(-[a-z0-9]{6})?$`)

var aliasRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func portsProblem(ports []store.AppPort) string {
	if len(ports) > maxPorts {
		return fmt.Sprintf("ports takes at most %d ports", maxPorts)
	}
	seen := map[string]bool{}
	for _, p := range ports {
		switch {
		case p.HostPort < 1 || p.HostPort > 65535 || p.ContainerPort < 1 || p.ContainerPort > 65535:
			return "ports: host_port and container_port must be between 1 and 65535"
		case p.Protocol != "tcp" && p.Protocol != "udp":
			return "ports: protocol must be tcp or udp"
		}
		if p.HostIP != "" {
			if _, err := netip.ParseAddr(p.HostIP); err != nil {
				return "ports: host_ip must be an IP address, like 127.0.0.1, or empty for every interface"
			}
		}
		key := fmt.Sprintf("%s/%d/%s", p.HostIP, p.HostPort, p.Protocol)
		if seen[key] {
			return fmt.Sprintf("ports: host port %d/%s is listed twice", p.HostPort, p.Protocol)
		}
		seen[key] = true
	}
	return ""
}

func aliasesProblem(aliases []string) string {
	if len(aliases) > maxAliases {
		return fmt.Sprintf("aliases takes at most %d names", maxAliases)
	}
	for i, a := range aliases {
		switch {
		case !aliasRe.MatchString(a):
			return "aliases: " + a + " is not a host name; use lowercase letters, digits and dashes, at most 63"
		case a == brand.Slug || strings.HasPrefix(a, brand.Slug+"-"):
			return "aliases: " + a + " is a name of the panel's own"
		case slices.Contains(aliases[:i], a):
			return "aliases: " + a + " is listed twice"
		}
	}
	return ""
}

// networkProblem says why the caller may not save next's ports and aliases over prev's;
// "" when they may (or did not change them).
func (s *Server) networkProblem(u store.User, prev, next store.AppInput) string {
	// Caddy and the panel resolve deployment names across projects. Keep
	// previously saved aliases editable but prevent new upstream collisions.
	for _, alias := range next.Aliases {
		if deploymentAlias.MatchString(alias) && !slices.Contains(prev.Aliases, alias) {
			return "this network alias is reserved for Dokyr deployments"
		}
	}
	if samePorts(prev.Ports, next.Ports) && slices.Equal(prev.Aliases, next.Aliases) {
		return ""
	}
	switch {
	case s.multiTenant && !u.PlatformAdmin:
		return "only a platform admin can publish ports or add network aliases"
	case !isAdmin(u):
		return "only an admin can publish ports or add network aliases"
	}
	return ""
}

func samePorts(a, b []store.AppPort) bool {
	return len(a) == len(b) && (len(a) == 0 || slices.Equal(a, b))
}
