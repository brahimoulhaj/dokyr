package webhooks

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

var recentPushes = struct {
	sync.Mutex
	until map[string]time.Time
}{until: make(map[string]time.Time)}

func seenPush(appID, commit string) bool {
	if commit == "" {
		return false
	}
	recentPushes.Lock()
	defer recentPushes.Unlock()
	now := time.Now()
	for key, expires := range recentPushes.until {
		if !now.Before(expires) {
			delete(recentPushes.until, key)
		}
	}
	key := appID + "\x00" + commit
	if _, ok := recentPushes.until[key]; ok {
		return true
	}
	recentPushes.until[key] = now.Add(2 * time.Minute)
	return false
}

// hookEvent is what a webhook request asks for. Git hosts send a push (with the branch
// in ref); a CI script calls with no event, optionally with an image tag.
type hookEvent struct {
	kind   string // "push", "ping", "call", or the host's own event name (ignored)
	branch string // push: the branch pushed; "" for a tag push
	delete bool   // push: the branch was deleted
	tag    string // call: deploy this image tag
	after  string // push: the commit the branch now points at, when the host says
	repo   string // push: owner/name of the repository, when the host says
	// push: the paths the pushed commits added, changed or removed. filesKnown is false
	// when the host did not list them all (a forced push, a new branch, more commits than
	// the payload carries): then nothing can be said about what changed.
	files      []string
	filesKnown bool
}

// maxHookBody is what GitHub caps a push payload at.
const maxHookBody = 25 << 20

func readHookEvent(r *http.Request) (hookEvent, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxHookBody+1))
	if err != nil {
		return hookEvent{}, err
	}
	if len(raw) > maxHookBody {
		return hookEvent{}, errors.New("webhook body is too large")
	}
	return parseHookEvent(r, raw)
}

func parseHookEvent(r *http.Request, raw []byte) (hookEvent, error) {
	event := strings.ToLower(firstHeader(r, "X-GitHub-Event", "X-Gitea-Event", "X-Forgejo-Event", "X-Gogs-Event", "X-Gitlab-Event"))
	var body struct {
		Ref     string `json:"ref"`
		Deleted bool   `json:"deleted"`
		Created bool   `json:"created"`
		Forced  bool   `json:"forced"`
		After   string `json:"after"`
		Tag     string `json:"tag"`
		Commits []struct {
			Added    []string `json:"added"`
			Modified []string `json:"modified"`
			Removed  []string `json:"removed"`
		} `json:"commits"`
		TotalCommits      int `json:"total_commits"`       // Gitea, Forgejo
		TotalCommitsCount int `json:"total_commits_count"` // GitLab, which lists 20 at most
		Repository        struct {
			FullName          string `json:"full_name"`           // GitHub, Gitea
			PathWithNamespace string `json:"path_with_namespace"` // GitLab
		} `json:"repository"`
		Project struct {
			PathWithNamespace string `json:"path_with_namespace"` // GitLab
		} `json:"project"`
	}
	// GitHub's default content type sends the JSON form-encoded, in a payload field.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		form, err := url.ParseQuery(string(raw))
		if err != nil {
			return hookEvent{}, errors.New("the form body could not be read")
		}
		raw = []byte(form.Get("payload"))
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		// Git hosts send JSON (GitHub only when the webhook's content type is application/json).
		if err := json.Unmarshal(raw, &body); err != nil {
			return hookEvent{}, errors.New("the body must be JSON")
		}
	}
	if tag := r.URL.Query().Get("tag"); tag != "" {
		body.Tag = tag
	}
	push := func() hookEvent {
		e := hookEvent{kind: "push", delete: body.Deleted || strings.Trim(body.After, "0") == "" && body.After != ""}
		if b, ok := strings.CutPrefix(body.Ref, "refs/heads/"); ok {
			e.branch = b
		}
		if !e.delete {
			e.after = body.After
		}
		e.repo = cmp.Or(body.Repository.FullName, body.Repository.PathWithNamespace, body.Project.PathWithNamespace)
		for _, c := range body.Commits {
			e.files = append(append(append(e.files, c.Added...), c.Modified...), c.Removed...)
		}
		// GitHub lists 2048 commits at most and says nothing of the rest.
		total := max(body.TotalCommits, body.TotalCommitsCount)
		e.filesKnown = len(body.Commits) > 0 && len(body.Commits) < 2048 && total <= len(body.Commits) && !body.Forced && !body.Created
		return e
	}
	switch event {
	case "push", "push hook":
		return push(), nil
	case "ping":
		return hookEvent{kind: "ping"}, nil
	case "":
		if body.Ref != "" { // a host that names no event but sends a push payload
			return push(), nil
		}
		return hookEvent{kind: "call", tag: body.Tag}, nil
	}
	return hookEvent{kind: event}, nil
}

func firstHeader(r *http.Request, names ...string) string {
	for _, n := range names {
		if v := r.Header.Get(n); v != "" {
			return v
		}
	}
	return ""
}

func withTag(image, tag string) string {
	repo := image
	if i := strings.Index(repo, "@"); i >= 0 {
		repo = repo[:i]
	}
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	return repo + ":" + tag
}

// watchPattern turns one pattern into a regular expression over a whole path.
func watchPattern(p string) *regexp.Regexp {
	dir := strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); {
		switch {
		case strings.HasPrefix(p[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(p[i:], "**"):
			b.WriteString(".*")
			i += 2
		case p[i] == '*':
			b.WriteString("[^/]*")
			i++
		case p[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(p[i : i+1]))
			i++
		}
	}
	if dir {
		b.WriteString("/.*$")
	} else {
		b.WriteString("(?:/.*)?$") // a folder named without the slash takes what is under it
	}
	return regexp.MustCompile(b.String())
}

// watchMatch tells whether any of the changed files is one the patterns watch. No
// pattern watches everything.
func watchMatch(patterns, files []string) bool {
	var include, exclude []*regexp.Regexp
	for _, p := range patterns {
		if rest, not := strings.CutPrefix(p, "!"); not {
			exclude = append(exclude, watchPattern(rest))
		} else {
			include = append(include, watchPattern(p))
		}
	}
	if len(include) == 0 && len(exclude) == 0 {
		return true
	}
	matches := func(res []*regexp.Regexp, f string) bool {
		for _, re := range res {
			if re.MatchString(f) {
				return true
			}
		}
		return false
	}
	for _, f := range files {
		f = strings.TrimPrefix(f, "/")
		if (len(include) == 0 || matches(include, f)) && !matches(exclude, f) {
			return true
		}
	}
	return false
}

func repoName(repository string) string {
	name := repository
	if u, err := url.Parse(repository); err == nil && u.Host != "" {
		name = u.Path
	} else if i := strings.Index(repository, ":"); i >= 0 {
		name = repository[i+1:]
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(name, "/"), ".git"))
}
