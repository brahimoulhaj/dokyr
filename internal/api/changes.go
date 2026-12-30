package api

import (
	"net/http"
	"slices"
	"time"

	"panel/internal/brand"
	"panel/internal/store"
)

// changesSettle is how long the stream waits after a write before sending, so a burst of
// writes (a deploy moving through its steps) goes out as one event, and the commit that
// triggered it has finished before the browser refetches.
const changesSettle = 150 * time.Millisecond

// metricsCheck is how often the stream looks for a fresh sample. The collectors keep the
// latest one in memory, so this costs a comparison, not a measurement.
const metricsCheck = time.Second

// handleChanges is the one live connection of a browser tab: browsers open only six to one
// address over plain HTTP, for all tabs together.
//
// "ready" comes first, then "change" with the tables that were written, as {"tables": [...]}:
// the browser refetches the data it shows from those, and no row content travels here. Each
// event's id is a position; a browser that comes back with it (resumeAfter) is told what
// changed meanwhile, and "ready" says {"missed": true} when the panel cannot know.
//
// ?host=1 and ?docker=1 add the metrics, as "host" and "docker" events: once at the start
// and again whenever the collectors take a new sample (every 5 s and 15 s).
func (s *Server) handleChanges(w http.ResponseWriter, r *http.Request) {
	position := resumeAfter(r)
	sub, known, stop := s.store.Changes().SubscribeSince(position)
	defer stop()
	// The server's own metrics are for platform admins on a panel shared by organisations,
	// as under /api/host/ and /api/docker/ (scope.go).
	mayMetrics := !s.multiTenant || userFrom(r.Context()).PlatformAdmin
	wantHost := mayMetrics && r.URL.Query().Get("host") == "1" && s.metrics != nil
	wantDocker := mayMetrics && !store.ProjectLimited(r.Context()) && r.URL.Query().Get("docker") == "1" && s.dockerMetrics != nil
	stream, err := startSSE(w)
	if err != nil {
		s.log.Error("change stream", "error", err)
		return
	}
	ctx, cancel := s.streamContext(r)
	defer cancel()
	// Waiting changes, if any, are not part of this position: they follow as an event.
	at := sub.Position()
	if known {
		at = position
	}
	if stream.event(at, "ready", map[string]bool{"missed": position != "" && !known}) != nil {
		return
	}
	var check <-chan time.Time
	if wantHost || wantDocker {
		ticker := time.NewTicker(metricsCheck)
		defer ticker.Stop()
		check = ticker.C
	}
	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	var hostAt, dockerAt time.Time
	for {
		if wantHost {
			if snap := s.metrics.Snapshot(); !snap.CollectedAt.IsZero() && !snap.CollectedAt.Equal(hostAt) {
				hostAt = snap.CollectedAt
				if stream.event("", "host", snap) != nil {
					return
				}
			}
		}
		if wantDocker {
			if snap := s.dockerMetrics.Snapshot(); !snap.CheckedAt.IsZero() && !snap.CheckedAt.Equal(dockerAt) {
				dockerAt = snap.CheckedAt
				snap.Mode = s.mode()
				if stream.event("", "docker", snap) != nil {
					return
				}
			}
		}
		select {
		case <-sub.Ready:
			select {
			case <-time.After(changesSettle):
			case <-ctx.Done():
				return
			}
			at := sub.Position()
			tables := sub.Drain()
			if len(tables) == 0 {
				continue
			}
			slices.Sort(tables)
			if stream.event(at, "change", map[string][]string{"tables": tables}) != nil {
				return
			}
		case <-check:
		case <-ping.C:
			// The session was checked when the stream opened; end it once that session is
			// signed out or expires.
			if c, err := r.Cookie(brand.SessionCookie()); err == nil {
				if _, err := s.accounts.SessionUser(ctx, c.Value); err != nil {
					_ = stream.event("", "end", map[string]string{"reason": "signed out"})
					return
				}
			}
			if stream.ping() != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}
