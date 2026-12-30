package store

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// Changes tells listeners which tables a committed transaction wrote, so the web UI can
// refetch what it shows instead of polling. Every write goes through SQLite, so catching
// it there means no code path can forget to announce a change.
//
// Only table names are sent, never row contents. Tables that change constantly or carry
// nothing the UI shows live (metric samples) are left out.
type Changes struct {
	mu   sync.Mutex
	subs map[*Subscription]struct{}
	// Every commit that writes a watched table gets the next number, and each table keeps
	// the last one it had: a listener that comes back is told what it missed. The numbers
	// start again with the process, so a position names the run it belongs to.
	run  string
	seq  int64
	last map[string]int64
}

func newChanges() *Changes {
	return &Changes{
		subs: map[*Subscription]struct{}{},
		run:  strconv.FormatInt(time.Now().UnixNano(), 36),
		last: map[string]int64{},
	}
}

// watchedTables are the tables whose changes are announced.
var watchedTables = map[string]bool{
	"projects": true, "apps": true, "app_health_checks": true, "deployments": true,
	"routes": true, "events": true,
	"db_instances": true, "db_operations": true, "db_backups": true, "backup_policies": true, "volume_backups": true,
	"db_databases": true, "db_users": true, "db_user_grants": true,
	"registries": true, "registry_tokens": true, "git_sources": true, "git_webhooks": true, "s3_connections": true, "s3_access_keys": true,
	"notification_channels": true, "alert_rules": true, "settings": true, "api_tokens": true,
	"sessions": true, "cron_jobs": true, "cron_job_runs": true, "oauth_grants": true,
	"org_members": true, "member_projects": true, "user_invites": true,
}

// Subscription collects the tables changed since it was last drained.
type Subscription struct {
	// Ready receives a value when changes are waiting; it never blocks the writer.
	Ready   chan struct{}
	mu      sync.Mutex
	pending map[string]struct{}
	run     string
	seq     int64
}

// Position is how far the subscription has heard. Read it before Drain: a change arriving
// between the two is then repeated after a reconnect instead of lost.
func (s *Subscription) Position() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run + "-" + strconv.FormatInt(s.seq, 10)
}

// Drain returns the tables changed since the last call and resets the set.
func (s *Subscription) Drain() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.pending))
	for table := range s.pending {
		out = append(out, table)
	}
	clear(s.pending)
	return out
}

// Subscribe starts collecting changes. Call the returned function to stop.
func (c *Changes) Subscribe() (*Subscription, func()) {
	sub, _, stop := c.SubscribeSince("")
	return sub, stop
}

// SubscribeSince also announces the tables changed since position, which an earlier
// subscription gave. It reports false when it cannot tell: no position, or one of another
// run of the panel.
func (c *Changes) SubscribeSince(position string) (*Subscription, bool, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sub := &Subscription{Ready: make(chan struct{}, 1), pending: map[string]struct{}{}, run: c.run, seq: c.seq}
	run, number, _ := strings.Cut(position, "-")
	since, err := strconv.ParseInt(number, 10, 64)
	known := err == nil && run == c.run && since >= 0 && since <= c.seq
	if known {
		for table, seq := range c.last {
			if seq > since {
				sub.pending[table] = struct{}{}
			}
		}
		if len(sub.pending) > 0 {
			sub.Ready <- struct{}{}
		}
	}
	c.subs[sub] = struct{}{}
	return sub, known, func() {
		c.mu.Lock()
		delete(c.subs, sub)
		c.mu.Unlock()
	}
}

func (c *Changes) publish(tables map[string]struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	for table := range tables {
		c.last[table] = c.seq
	}
	for sub := range c.subs {
		sub.mu.Lock()
		sub.seq = c.seq
		for table := range tables {
			sub.pending[table] = struct{}{}
		}
		sub.mu.Unlock()
		select {
		case sub.Ready <- struct{}{}:
		default: // already signalled; the reader picks these up with the rest
		}
	}
}

// changeHubs maps a DSN to its store's hub. SQLite connection hooks are registered on
// the driver, once for every store, so each new connection finds its hub by DSN.
var changeHubs sync.Map // string -> *Changes

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		value, ok := changeHubs.Load(dsn)
		if !ok {
			return nil
		}
		hooks, ok := conn.(sqlite.HookRegisterer)
		if !ok {
			return nil
		}
		hub := value.(*Changes)
		// A connection runs one statement at a time, so this set needs no lock.
		pending := map[string]struct{}{}
		hooks.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) {
			if d.DatabaseName == "main" && watchedTables[d.TableName] {
				pending[d.TableName] = struct{}{}
			}
		})
		hooks.RegisterCommitHook(func() int32 {
			if len(pending) > 0 {
				hub.publish(pending)
				clear(pending)
			}
			return 0 // let the commit go ahead
		})
		hooks.RegisterRollbackHook(func() { clear(pending) })
		return nil
	})
}
