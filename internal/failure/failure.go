// Package failure recognises, in the text of an error, the causes people meet often, and
// says each one in a plain sentence. The text comes from git, a registry or Docker, or from
// the panel, and is stored as it came: recognising it when it is shown also explains the
// failures of before.
//
// A wrong guess misleads more than a raw text does. So each cause is matched on the exact
// words of the program that says it, and only where that program speaks: what an app or a
// build printed last is part of some errors, and could say anything.
package failure

import (
	"fmt"
	"regexp"
)

// Cause is what went wrong. Code is what the web app picks a fix by; it never changes.
type Cause struct {
	Code    string
	Message string // in English; internal/i18n has the translations
	// Then is a second sentence, on what the failure left behind; mostly empty.
	Then string
}

type cause struct {
	code string
	re   *regexp.Regexp
	// say writes the sentence from the groups the expression captured.
	say func(m []string) string
}

// say is a sentence for people: the catalog test of internal/i18n reads its calls.
func say(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func when(code, re string, say func(m []string) string) cause {
	return cause{code, regexp.MustCompile("(?s)" + re), say}
}

// The first that matches wins: what the app or the build says comes before the rest, which
// may look anywhere in the text.
var causes = []cause{
	// The container.
	when("platform", `^the container exited right after start .*: exec [^ ]+: exec format error$`, func([]string) string {
		return say("The image is made for another type of processor than this server's.")
	}),
	when("exited", `^the container exited right after start \(exit code (\d+)\): (.+)$`, func(m []string) string {
		return say("The app stopped right after it started (exit code %s). Its last line was: %s", m[1], m[2])
	}),
	when("exited", `^the container exited right after start \(exit code (\d+)\)`, func(m []string) string {
		return say("The app stopped right after it started (exit code %s) and printed nothing.", m[1])
	}),
	when("memory", `^the container was killed for exceeding its memory limit`, func([]string) string {
		return say("The app used more memory than its limit, and was stopped.")
	}),
	when("port", `^health check failed \d+ times in a row: .*dial tcp [^ ]*:(\d+): connect: connection refused$`, func(m []string) string {
		return say("Nothing answers on port %s of the app. Check that it is the port the app listens on, and that the app listens on 0.0.0.0, not only on localhost.", m[1])
	}),
	when("health", `^health check failed \d+ times in a row: answered (\d+), expected `, func(m []string) string {
		return say("The app answered its health check with the status %s, which counts as a failure.", m[1])
	}),
	when("health", `^health check failed \d+ times in a row: .*(?:i/o timeout|context deadline exceeded)`, func([]string) string {
		return say("The app did not answer its health check in time.")
	}),

	// The repository.
	when("git_private", `^git (?:clone|ls-remote): .*could not read Username for '`, func([]string) string {
		return say("This repository is private, or does not exist.")
	}),
	when("git_access", `^git (?:clone|ls-remote): .*Authentication failed for '`, func([]string) string {
		return say("The Git host refused the access token of this connection.")
	}),
	when("git_access", `^git (?:clone|ls-remote): the Git server refused the deploy key`, func([]string) string {
		return say("The Git server refused the deploy key. Add its public key to the repository; read access is enough.")
	}),
	when("git_access", `^git (?:clone|ls-remote): .*(?:fatal: repository '[^']*' not found|ERROR: Repository not found)`, func([]string) string {
		return say("This repository does not exist, or the Git connection has no access to it.")
	}),
	when("git_branch", `^git (?:clone|ls-remote): .*fatal: Remote branch ([^ ]+) not found in upstream`, func(m []string) string {
		return say("The repository has no branch %s.", m[1])
	}),
	when("git_branch", `^git ls-remote: the repository has no branch ([^ ]+)$`, func(m []string) string {
		return say("The repository has no branch %s.", m[1])
	}),
	when("git_host", `^git (?:clone|ls-remote): .*Could not resolve host: ([^ ]+)$`, func(m []string) string {
		return say("This server cannot find %s. Check the address, and the DNS of the server.", m[1])
	}),
	when("build_path", `^Dockerfile "([^"]*)" in the build context: not found in the repository$`, func(m []string) string {
		return say("The repository has no file %s.", m[1])
	}),
	when("build_path", `^build context "([^"]*)": not found in the repository$`, func(m []string) string {
		return say("The repository has no folder %s.", m[1])
	}),

	// The image.
	when("platform", `^pull ([^ ]+): .*no matching manifest for ([^ ]+)`, func(m []string) string {
		return say("The image %s has no version for this server's processor (%s).", m[1], m[2])
	}),
	when("image_limit", `^pull ([^ ]+): .*toomanyrequests`, func([]string) string {
		return say("The registry limits how much can be downloaded without an account, and this server has reached the limit. Sign in to the registry, or try again later.")
	}),
	when("image_access", `^pull ([^ ]+): .*(?:pull access denied for|error from registry: denied|unauthorized: |the registry refused the username or password)`, func(m []string) string {
		return say("The image %s does not exist, or it is private and needs a registry login.", m[1])
	}),
	when("image_missing", `^pull ([^ ]+): .*(?:manifest unknown|manifest for [^ ]+ not found|failed to resolve reference "[^"]*": [^ ]+: not found$)`, func(m []string) string {
		return say("The image %s does not exist. Check its name and its tag.", m[1])
	}),

	// The databases and variables.
	when("database_reach", `^database reference \$\{db\.([a-z][a-z0-9-]*)[^ ]*\} does not exist on this network$`, func(m []string) string {
		return say("This app cannot reach a database named %s.", m[1])
	}),
	when("database_reach", `^database reference [^ ]+: ([^ ]+) is accessible from all projects, but this app is on the server's shared network;`, func(m []string) string {
		return say("This app cannot reach a database named %s.", m[1])
	}),
	when("database_access", `^this database reference cannot be used: the user ([^ ]+) has no access to database ([^ ]+) of ([^ ]+);`, func(m []string) string {
		return say("The user %s has no access to the database %s of %s.", m[1], m[2], m[3])
	}),
	when("database_missing", `^this database reference cannot be used: the instance ([^ ]+) has no database ([^ ]+) \(`, func(m []string) string {
		return say("%s has no database named %s.", m[1], m[2])
	}),
	when("database_stopped", `^database ([^ ]+) must be running before deploying the app: it is still starting$`, func(m []string) string {
		return say("The database %s is taking long to start. Deploy again once it is running.", m[1])
	}),
	when("database_stopped", `^database ([^ ]+) must be running before deploying the app$`, func(m []string) string {
		return say("The database %s is not running. Start it, then deploy again.", m[1])
	}),
	when("variable", `^the project has no variable (.+) \(referenced as \$\{project\.`, func(m []string) string {
		return say("This app uses a project variable that does not exist: %s.", m[1])
	}),
	when("app_reach", `^app reference \$\{app\.([^.}]+)[^ ]*\} does not exist on this network$`, func(m []string) string {
		return say("This app cannot reach an app named %s.", m[1])
	}),

	// The server. These come from Docker, whatever the panel was doing.
	when("docker", `failed to connect to the docker API at |Cannot connect to the Docker daemon|permission denied while trying to connect to the docker API at `, func([]string) string {
		return say("Docker is not answering on this server. Check that it is running.")
	}),
	when("addresses", `all predefined address pools have been fully subnetted|could not find an available, non-overlapping IPv4 address pool`, func([]string) string {
		return say("This server has no free address range left for another network. Remove the Docker networks that are no longer used.")
	}),
	when("disk", `no space left on device`, func([]string) string {
		return say("The disk of this server is full. Free some space, then try again.")
	}),
}

// How deploy ends an error when the version before had to be started again (deploy.run).
var left = regexp.MustCompile(`(?s)^(.*?); the previous container (was started again$|could not be started again: |was not started, because )`)

// Explain tells the cause of an error, when it is a known one.
func Explain(text string) (Cause, bool) {
	then := ""
	if m := left.FindStringSubmatch(text); m != nil {
		text = m[1]
		switch m[2] {
		case "could not be started again: ":
			then = say("The version before could not be started again, so the app is down.")
		case "was not started, because ":
			then = say("The version before was not started: the new one may still be using its volume. The app is down.")
		}
	}
	for _, c := range causes {
		if m := c.re.FindStringSubmatch(text); m != nil {
			return Cause{Code: c.code, Message: c.say(m), Then: then}, true
		}
	}
	return Cause{}, false
}
