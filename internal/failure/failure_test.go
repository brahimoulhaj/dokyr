package failure

import "testing"

// The texts are what git 2, Docker 27 and 29 and the panel really answer.
func TestExplain(t *testing.T) {
	const git = "git clone: exit status 128: "
	for _, c := range []struct{ text, code, message string }{
		{git + "fatal: could not read Username for 'https://github.com': terminal prompts disabled", "git_private", "This repository is private, or does not exist."},
		{git + "fatal: Authentication failed for 'https://github.com/a/b/'", "git_access", "The Git host refused the access token of this connection."},
		{git + "fatal: repository 'https://github.com/a/b/' not found", "git_access", "This repository does not exist, or the Git connection has no access to it."},
		{"git clone: ERROR: Repository not found.", "git_access", "This repository does not exist, or the Git connection has no access to it."},
		{"git clone: the Git server refused the deploy key: add its public key to the repository (read access is enough)", "git_access", "The Git server refused the deploy key. Add its public key to the repository; read access is enough."},
		{git + "fatal: Remote branch feat/x not found in upstream origin", "git_branch", "The repository has no branch feat/x."},
		{"git ls-remote: the repository has no branch dev", "git_branch", "The repository has no branch dev."},
		{git + "fatal: unable to access 'https://git.example/x/y/': Could not resolve host: git.example", "git_host", "This server cannot find git.example. Check the address, and the DNS of the server."},
		{`Dockerfile "docker/Dockerfile" in the build context: not found in the repository`, "build_path", "The repository has no file docker/Dockerfile."},
		{`build context "api": not found in the repository`, "build_path", "The repository has no folder api."},

		{`pull nginx:nope: failed to resolve reference "docker.io/library/nginx:nope": docker.io/library/nginx:nope: not found`, "image_missing", "The image nginx:nope does not exist. Check its name and its tag."},
		{"pull nginx:nope: executor: not found: manifest for nginx:nope not found: manifest unknown: manifest unknown", "image_missing", "The image nginx:nope does not exist. Check its name and its tag."},
		{"pull a/b:1: pull access denied for a/b, repository does not exist or may require 'docker login'", "image_access", "The image a/b:1 does not exist, or it is private and needs a registry login."},
		{"pull ghcr.io/a/b:1: error from registry: denied\ndenied", "image_access", "The image ghcr.io/a/b:1 does not exist, or it is private and needs a registry login."},
		{"pull a/b:1: unauthorized: authentication required", "image_access", "The image a/b:1 does not exist, or it is private and needs a registry login."},
		{"pull a/b:1: executor: not found: no matching manifest for linux/arm64/v8 in the manifest list entries: no match for platform in manifest: not found", "platform", "The image a/b:1 has no version for this server's processor (linux/arm64/v8)."},
		{"pull redis:8: toomanyrequests: You have reached your unauthenticated pull rate limit.", "image_limit", ""},

		{"database reference ${db.main.URL} does not exist on this network", "database_reach", "This app cannot reach a database named main."},
		{"database reference ${db.main.my.shop.URL} does not exist on this network", "database_reach", "This app cannot reach a database named main."},
		{"database reference ${db.main.URL}: main is accessible from all projects, but this app is on the server's shared network; choose Isolated", "database_reach", "This app cannot reach a database named main."},
		{"this database reference cannot be used: the user app has no access to database shop of main; give it access under Databases & users (${db.main.shop.URL})", "database_access", "The user app has no access to the database shop of main."},
		{"this database reference cannot be used: the instance main has no database shop (${db.main.shop.URL})", "database_missing", "main has no database named shop."},
		{"database main must be running before deploying the app", "database_stopped", "The database main is not running. Start it, then deploy again."},
		{"database main must be running before deploying the app: it is still starting", "database_stopped", "The database main is taking long to start. Deploy again once it is running."},
		{"the project has no variable A, B (referenced as ${project.A})", "variable", "This app uses a project variable that does not exist: A, B."},
		{"app reference ${app.api.HOST} does not exist on this network", "app_reach", "This app cannot reach an app named api."},

		{"health check failed 3 times in a row: dial tcp 172.18.0.5:3000: connect: connection refused", "port", ""},
		{`health check failed 3 times in a row: Get "http://app-1:3000/": dial tcp 172.18.0.5:3000: connect: connection refused`, "port", ""},
		{"health check failed 3 times in a row: answered 404, expected 2xx or 3xx", "health", "The app answered its health check with the status 404, which counts as a failure."},
		{`health check failed 3 times in a row: Get "http://app-1:3000/": context deadline exceeded`, "health", "The app did not answer its health check in time."},
		{"the container was killed for exceeding its memory limit: Killed", "memory", ""},
		{"the container exited right after start (exit code 0)", "exited", "The app stopped right after it started (exit code 0) and printed nothing."},
		{"the container exited right after start (exit code 1): exec /app/run: exec format error", "platform", ""},

		{"inspect container dokyr-powerdns: failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct", "docker", "Docker is not answering on this server. Check that it is running."},
		{"prepare project network: no free subnet in 10.0.0.0/8 either: Error response from daemon: all predefined address pools have been fully subnetted", "addresses", ""},
		{"docker build: exit status 1: ERROR: failed to solve: write /x: no space left on device", "disk", ""},
	} {
		got, ok := Explain(c.text)
		if !ok || got.Code != c.code || c.message != "" && got.Message != c.message || got.Then != "" {
			t.Errorf("%s\n = %+v, %v\nwant %s: %s", c.text, got, ok, c.code, c.message)
		}
	}

	// What an app or a build prints is quoted, never taken for the panel's own trouble.
	for _, line := range []string{
		"failed to connect to the docker API at unix:///var/run/docker.sock", "write /tmp/x: no space left on device",
		"dial tcp 10.0.0.2:5432: connect: connection refused", "fatal: could not read Username for 'https://github.com'",
	} {
		if got, _ := Explain("the container exited right after start (exit code 1): " + line); got.Code != "exited" {
			t.Errorf("an app that printed %q = %+v", line, got)
		}
	}
	for _, text := range []string{
		"", "cancelled by the user", "interrupted: the panel restarted during this deployment",
		"railpack: exit status 1: fatal: could not read Username for 'https://github.com'",
		"docker build: exit status 1: manifest unknown", "docker build: exit status 1: dial tcp 1.2.3.4:443: connect: connection refused",
		"git clone: exit status 128: fatal: early EOF", "pull a/b:1: unexpected EOF",
	} {
		if got, ok := Explain(text); ok {
			t.Errorf("%q was explained as %+v", text, got)
		}
	}
}

// What became of the version before matters more than why the new one failed.
func TestExplainRollback(t *testing.T) {
	const why = "the container was killed for exceeding its memory limit"
	for end, then := range map[string]string{
		"": "",
		"; the previous container was started again":                                                            "",
		"; the previous container could not be started again: failed to connect to the docker API at unix:///x": "The version before could not be started again, so the app is down.",
		"; the previous container was not started, because the new one may still run on the same volume":        "The version before was not started: the new one may still be using its volume. The app is down.",
	} {
		if got, ok := Explain(why + end); !ok || got.Code != "memory" || got.Then != then {
			t.Errorf("%q = %+v, %v", end, got, ok)
		}
	}
}
