package api

import (
	"context"
	"slices"
	"sync"
	"time"

	"panel/internal/builder"
	"panel/internal/gitsource"
	"panel/internal/store"
)

// BranchReader looks at a branch of a remote repository; *builder.Local implements it.
type BranchReader interface {
	// Head is the commit the branch is on.
	Head(ctx context.Context, src store.GitSource, auth builder.Auth) (string, error)
	// ChangedFiles lists the paths that differ between two commits.
	ChangedFiles(ctx context.Context, src store.GitSource, auth builder.Auth, from, to string) ([]string, error)
}

const (
	// FollowInterval is how often the branches of Git apps are looked at.
	FollowInterval = time.Minute
	// reportedEvery is how many rounds pass between two looks at a branch whose pushes the
	// Git host reports: only a delivery that did not arrive is found this way.
	reportedEvery = 10
	// followRetryMax caps the wait after a repository could not be read, which doubles.
	followRetryMax = 15 * time.Minute
	followTimeout  = time.Minute
	followParallel = 4
)

// branchKey is what one look at a remote answers for: the apps that share it share the look.
type branchKey struct{ connection, repository, branch string }

type branchFailure struct {
	count int
	until time.Time // not looked at again before
}

type branchFollower struct {
	s        *Server
	reader   BranchReader
	interval time.Duration
	round    int

	mu     sync.Mutex
	failed map[branchKey]branchFailure
}

// PrepareFollow runs once, on the first start of a panel that follows branches. Until then
// only a GitHub App with a webhook deployed on push; the setting read "on" for the other Git
// apps too, without any effect. It is turned off for them, so that an update does not start
// deploying apps by itself. Apps created from then on have it on.
func (s *Server) PrepareFollow(ctx context.Context) error {
	if _, done, err := s.store.GetSetting(ctx, store.SettingFollowGit); err != nil || done {
		return err
	}
	apps, err := s.store.PushDeployGitApps(ctx)
	if err != nil {
		return err
	}
	if len(apps) > 0 {
		reported, err := s.pushReported(ctx)
		if err != nil {
			return err
		}
		for _, a := range apps {
			if reported(a) {
				continue
			}
			if err := s.store.SetAppPushDeploy(ctx, a.ID, false); err != nil {
				return err
			}
		}
	}
	return s.store.SetSetting(ctx, store.SettingFollowGit, "true")
}

// pushReported returns whether the Git host tells the panel about the pushes of an app: a
// GitHub App with a webhook, or a GitLab webhook that reported one already (one that never
// did may not reach the panel).
func (s *Server) pushReported(ctx context.Context) (func(store.App) bool, error) {
	conns := map[string]gitsource.Connection{}
	if s.git != nil {
		list, err := s.git.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			conns[c.ID] = c
		}
	}
	return func(a store.App) bool {
		c := conns[a.Git.ConnectionID]
		return c.PushEvents || slices.ContainsFunc(c.WebhookRepos, func(r gitsource.WebhookRepo) bool {
			return r.Installed && r.Error == "" && !r.LastDeliveryAt.IsZero() && r.Covers(a.Git.Repository)
		})
	}, nil
}

// FollowBranches deploys Git apps when their branch moves, until ctx ends. It needs nothing
// from the Git host, so it works for a public repository, a read-only token, a deploy key,
// and a panel the host cannot reach.
func (s *Server) FollowBranches(ctx context.Context, reader BranchReader, interval time.Duration) {
	f := s.newFollower(reader, interval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		f.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) newFollower(reader BranchReader, interval time.Duration) *branchFollower {
	return &branchFollower{s: s, reader: reader, interval: interval, failed: map[branchKey]branchFailure{}}
}

// look runs one round.
func (f *branchFollower) look(ctx context.Context) {
	round := f.round
	f.round++
	apps, err := f.s.store.AppsToFollow(ctx)
	if err != nil {
		if ctx.Err() == nil {
			f.s.log.Error("follow branches", "error", err)
		}
		return
	}
	if len(apps) == 0 {
		return
	}
	reported, err := f.s.pushReported(ctx)
	if err != nil {
		if ctx.Err() == nil {
			f.s.log.Error("follow branches", "error", err)
		}
		return
	}
	groups := map[branchKey][]store.App{}
	for _, a := range apps {
		if reported(a) && round%reportedEvery != 0 {
			continue
		}
		key := branchKey{a.Git.ConnectionID, a.Git.Repository, a.Git.Branch}
		groups[key] = append(groups[key], a)
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, followParallel)
	for key, apps := range groups {
		if f.waiting(key) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			f.check(ctx, key, apps)
		}()
	}
	wg.Wait()
}

func (f *branchFollower) waiting(key branchKey) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return time.Now().Before(f.failed[key].until)
}

// note remembers how reading a branch went. A repository that cannot be read is tried less
// and less often: a server may ban an address that keeps failing to sign in.
func (f *branchFollower) note(key branchKey, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.failed, key)
		return
	}
	n := f.failed[key].count + 1
	f.failed[key] = branchFailure{count: n, until: time.Now().Add(min(f.interval<<min(n, 10), followRetryMax))}
	if n == 1 {
		f.s.log.Warn("cannot follow a branch; trying again later", "repository", key.repository, "branch", key.branch, "error", err)
	}
}

// check deploys the apps of one branch that are behind it.
func (f *branchFollower) check(ctx context.Context, key branchKey, apps []store.App) {
	ctx, cancel := context.WithTimeout(ctx, followTimeout)
	defer cancel()
	src := apps[0].Git
	auth, head, err := f.head(ctx, src)
	if err != nil && context.Cause(ctx) == context.Canceled {
		return // the panel is stopping
	}
	f.note(key, err)
	if err != nil {
		return
	}
	for _, a := range apps {
		switch a.BranchCommit {
		case head:
			continue
		case "": // first look: only what is pushed from now on deploys
			f.s.noteCommit(ctx, a, head)
			continue
		}
		if len(a.WatchPaths) > 0 {
			files, err := f.reader.ChangedFiles(ctx, src, auth, a.BranchCommit, head)
			// Unknown (a server that does not hand out the old commit): deploy, like a push
			// that does not list its files.
			if err != nil {
				f.s.log.Warn("cannot tell what a push changed", "app", a.Name, "error", err)
			} else if !watchMatch(a.WatchPaths, files) {
				f.s.noteCommit(ctx, a, head)
				continue
			}
		}
		f.deploy(ctx, a, head)
	}
}

func (f *branchFollower) head(ctx context.Context, src store.GitSource) (builder.Auth, string, error) {
	var auth builder.Auth
	if src.ConnectionID != "" && f.s.git != nil {
		var err error
		if auth, err = f.s.git.Credentials(ctx, src.ConnectionID, src.Repository); err != nil {
			return auth, "", err
		}
	}
	head, err := f.reader.Head(ctx, src, auth)
	return auth, head, err
}

// deploy deploys a for the commit its branch moved to, unless something else saw to it, or
// the app was changed, since the round began.
func (f *branchFollower) deploy(ctx context.Context, a store.App, head string) {
	s := f.s
	now, err := s.store.GetApp(ctx, a.ID)
	if err != nil || !now.PushDeploy || now.DesiredState != a.DesiredState || now.BranchCommit != a.BranchCommit ||
		now.SourceType != a.SourceType || now.Git != a.Git || s.pushes.seen(a.ID, head) {
		return
	}
	if _, _, err := s.deployer.DeployOrQueue(ctx, a.ID, "push"); err != nil {
		s.log.Warn("follow branches: deploy", "app", a.Name, "error", err)
		return // not noted: a later round tries again
	}
	s.noteCommit(ctx, a, head)
	if err := s.store.AddEvent(ctx, store.Event{Actor: "system", Action: "app.deploy", TargetType: "app", TargetID: a.ID, TargetName: a.Name, Detail: "push"}); err != nil {
		s.log.Error("record event", "error", err)
	}
}
