package store

import "regexp"

var (
	accountName = `[A-Za-z0-9_][A-Za-z0-9_.-]{0,31}`
	runAsRe     = regexp.MustCompile(`^` + accountName + `(:` + accountName + `)?$`)
	groupRe     = regexp.MustCompile(`^` + accountName + `$`)
)

// ValidRunAs tells whether an app may run as v: "", a user, or a user and a group.
func ValidRunAs(v string) bool { return v == "" || runAsRe.MatchString(v) }

// ValidGroups tells whether groups can be the extra groups of an app's user.
func ValidGroups(groups []string) bool {
	for _, g := range groups {
		if !groupRe.MatchString(g) {
			return false
		}
	}
	return len(groups) <= 32
}
