package mcpapi

import (
	"strings"
)

const (
	maxWatchPaths   = 50
	maxWatchPathLen = 200
)

// cleanWatchPaths trims the patterns and drops empty and repeated ones.
func cleanWatchPaths(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.TrimSpace(p)
		not := strings.HasPrefix(p, "!")
		p = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(p, "!"), "./"), "/")
		if p == "" {
			continue
		}
		if not {
			p = "!" + p
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func validWatchPaths(paths []string) bool {
	if len(paths) > maxWatchPaths {
		return false
	}
	for _, p := range paths {
		p = strings.TrimPrefix(p, "!")
		if p == "" || len(p) > maxWatchPathLen || strings.ContainsAny(p, "\x00\r\n\\") {
			return false
		}
		for _, seg := range strings.Split(strings.TrimSuffix(p, "/"), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return false
			}
		}
	}
	return true
}
