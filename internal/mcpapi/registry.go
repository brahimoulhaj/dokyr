package mcpapi

import (
	"app/internal/registry"
	"app/internal/store"
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"
)

// BuiltinRegistry is the built-in registry; *registry.Service implements it.
type BuiltinRegistry interface {
	Apply(ctx context.Context) error
	State(ctx context.Context) string
	SystemUser() string
	Address(rs store.RegistrySettings) string
	Token(ctx context.Context, user, password, service string, scopes []string) (string, error)
	CheckEvents(authorization string) bool
	Repositories(ctx context.Context) ([]string, error)
	Tags(ctx context.Context, repo string) ([]string, error)
	TagDetail(ctx context.Context, repo, tag string) (registry.TagDetail, error)
	DeleteTag(ctx context.Context, repo, tag string) error
	GarbageCollect(ctx context.Context) (string, error)
}

// SetRegistry connects the built-in registry; without one its endpoints answer 503.
func (s *Server) SetRegistry(r BuiltinRegistry) { s.registry = r }

func (s *Server) requireRegistry(w http.ResponseWriter) bool {
	if s.registry == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the built-in registry is not available in this panel")
		return false
	}
	return true
}

// registryDomain is the built-in registry's domain while it is on; "" otherwise.
func (s *Server) registryDomain(ctx context.Context) string {
	rs, err := s.store.GetRegistrySettings(ctx)
	if err != nil || !rs.Enabled {
		return ""
	}
	return rs.Domain
}

type registrySettingsJSON struct {
	Enabled      bool   `json:"enabled"`
	Domain       string `json:"domain"`
	BuildCache   bool   `json:"build_cache"`
	TLSMode      string `json:"tls_mode"`          // "auto" or "http_only"
	S3Connection string `json:"s3_connection_id"`  // "" = a Docker volume on this server
	Address      string `json:"address,omitempty"` // domain[:port], what docker login and image names use
	State        string `json:"state,omitempty"`   // the container: off, running, missing, …
	SystemUser   string `json:"system_user,omitempty"`
}

func (s *Server) handleGetRegistrySettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireRegistry(w) {
		return
	}
	rs, err := s.store.GetRegistrySettings(r.Context())
	if err != nil {
		s.internal(w, "registry settings", err)
		return
	}
	conn, _, err := s.store.GetSetting(r.Context(), store.SettingRegistryS3)
	if err != nil {
		s.internal(w, "registry settings", err)
		return
	}
	mode := rs.TLSMode
	if mode == "" {
		mode = store.TLSAuto
	}
	writeJSON(w, http.StatusOK, registrySettingsJSON{Enabled: rs.Enabled, Domain: rs.Domain, BuildCache: rs.BuildCache, TLSMode: mode,
		S3Connection: conn, Address: s.registry.Address(rs), State: s.registry.State(r.Context()), SystemUser: s.registry.SystemUser()})
}

type registryTokenJSON struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	Token      string     `json:"token,omitempty"` // only in the answer that creates it
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func toRegistryTokenJSON(t store.RegistryToken) registryTokenJSON {
	out := registryTokenJSON{ID: t.ID, Name: t.Name, Scope: t.Scope, CreatedAt: t.CreatedAt}
	if !t.LastUsedAt.IsZero() {
		out.LastUsedAt = &t.LastUsedAt
	}
	return out
}

func (s *Server) handleListRegistryTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListRegistryTokens(r.Context())
	if err != nil {
		s.internal(w, "list registry tokens", err)
		return
	}
	writeJSON(w, http.StatusOK, mapSlice(list, toRegistryTokenJSON))
}

type repositoryJSON struct {
	Name string    `json:"name"`
	Size int64     `json:"size"` // stored size of all its tags, shared layers counted once
	Tags []tagJSON `json:"tags"`
}

type tagJSON struct {
	Name      string   `json:"name"`
	Digest    string   `json:"digest,omitempty"`
	Size      int64    `json:"size"`
	Platforms []string `json:"platforms"`
}

func (s *Server) handleListRepositories(w http.ResponseWriter, r *http.Request) {
	if !s.requireRegistry(w) {
		return
	}
	if s.registryDomain(r.Context()) == "" {
		writeJSON(w, http.StatusOK, []repositoryJSON{})
		return
	}
	repos, err := s.registry.Repositories(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "registry", err.Error())
		return
	}
	out := make([]repositoryJSON, 0, len(repos))
	for _, name := range repos {
		tags, err := s.registry.Tags(r.Context(), name)
		if err != nil {
			writeError(w, http.StatusBadGateway, "registry", err.Error())
			return
		}
		if len(tags) == 0 {
			continue // every tag deleted: nothing to show until garbage collection
		}
		rj := repositoryJSON{Name: name, Tags: make([]tagJSON, 0, len(tags))}
		blobs := map[string]int64{}
		for _, tag := range tags {
			tj := tagJSON{Name: tag, Platforms: []string{}}
			// A tag whose manifest cannot be read is still listed, without its details.
			if d, err := s.registry.TagDetail(r.Context(), name, tag); err == nil {
				tj.Digest, tj.Size, tj.Platforms = d.Digest, d.Size, d.Platforms
				for digest, size := range d.Blobs {
					blobs[digest] = size
				}
			} else {
				s.log.Warn("registry tag detail", "repo", name, "tag", tag, "err", err)
			}
			rj.Tags = append(rj.Tags, tj)
		}
		for _, size := range blobs {
			rj.Size += size
		}
		out = append(out, rj)
	}
	writeJSON(w, http.StatusOK, out)
}

var (
	repoNameRe = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*(/[a-z0-9]+([._-][a-z0-9]+)*)*$`)
	repoTagRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
)

func (s *Server) handleDeleteRepositoryTag(w http.ResponseWriter, r *http.Request) {
	if !s.requireRegistry(w) {
		return
	}
	repo, tag := r.PathValue("repo"), r.URL.Query().Get("tag")
	if !repoNameRe.MatchString(repo) || !repoTagRe.MatchString(tag) {
		invalid(w, "repository or tag is not valid")
		return
	}
	err := s.registry.DeleteTag(r.Context(), repo, tag)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "registry", err.Error())
		return
	}
	s.audit(r, "registry.tag_delete", "registry", repo, repo+":"+tag, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleSetPushDeploy turns deploy-on-push on or off for one app.
func (s *Server) handleSetPushDeploy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a, err := s.store.GetApp(r.Context(), r.PathValue("id"))
	if s.storeError(w, "get app", err, "") {
		return
	}
	if err := s.store.SetAppPushDeploy(r.Context(), a.ID, in.On); s.storeError(w, "set push deploy", err, "") {
		return
	}
	s.audit(r, "app.push_deploy", "app", a.ID, a.Name, map[bool]string{true: "on", false: "off"}[in.On])
	a.PushDeploy = in.On
	writeJSON(w, http.StatusOK, toAppJSON(a))
}
