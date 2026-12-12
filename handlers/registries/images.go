package registries

import (
	"log/slog"
	"net/http"
	"regexp"

	"go.laravel.com/web"

	"app/internal/store"
	"app/models"
	"app/services"
	"app/teams"
)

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

func Repositories(r *web.Request) *web.Response {
	reg := services.From(r).Registry
	if reg == nil {
		return web.JSON(map[string]string{"message": "Registry unavailable"}).WithStatus(http.StatusServiceUnavailable)
	}
	repos, err := reg.Repositories(r)
	if err != nil {
		return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusBadGateway)
	}
	out := make([]repositoryJSON, 0, len(repos))
	for _, name := range repos {
		tags, err := reg.Tags(r, name)
		if err != nil {
			return web.JSON(map[string]string{"message": err.Error()}).WithStatus(http.StatusBadGateway)
		}
		if len(tags) == 0 {
			continue // every tag deleted: nothing to show until garbage collection
		}
		rj := repositoryJSON{Name: name, Tags: make([]tagJSON, 0, len(tags))}
		blobs := map[string]int64{}
		for _, tag := range tags {
			tj := tagJSON{Name: tag, Platforms: []string{}}
			// A tag whose manifest cannot be read is still listed, without its details.
			if d, err := reg.TagDetail(r, name, tag); err == nil {
				tj.Digest, tj.Size, tj.Platforms = d.Digest, d.Size, d.Platforms
				if tj.Platforms == nil {
					tj.Platforms = []string{}
				}
				for digest, size := range d.Blobs {
					blobs[digest] = size
				}
			} else {
				slog.Warn("registry tag detail", "repo", name, "tag", tag, "err", err)
			}
			rj.Tags = append(rj.Tags, tj)
		}
		for _, size := range blobs {
			rj.Size += size
		}
		out = append(out, rj)
	}
	return web.JSON(out)
}

var (
	repoNameRe = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*(/[a-z0-9]+([._-][a-z0-9]+)*)*$`)
	repoTagRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
)

func DeleteTag(r *web.Request) *web.Response {
	repo, tag := r.URL.Query().Get("repo"), r.URL.Query().Get("tag")
	if !repoNameRe.MatchString(repo) || !repoTagRe.MatchString(tag) {
		return web.Invalid("repo", "repository or tag is not valid")
	}
	if denied := checkImageAccess(r); denied != nil {
		return denied
	}
	return queueImageJob(r, "registry.tag_delete", "Remove "+repo+":"+tag, repo+":"+tag)
}
func GarbageCollect(r *web.Request) *web.Response {
	if denied := checkImageAccess(r); denied != nil {
		return denied
	}
	return queueImageJob(r, "registry.gc", "Clean up registry", "")
}
func checkImageAccess(r *web.Request) *web.Response {
	team := teams.FromContext(r)
	if team == nil || (team.Role != models.Admin && team.Role != models.Owner) {
		return web.Abort(http.StatusForbidden)
	}
	reg := services.From(r).Registry
	if reg == nil {
		return web.Abort(http.StatusServiceUnavailable)
	}
	return nil
}

func queueImageJob(r *web.Request, kind, label, arg string) *web.Response {
	if _, err := services.Store(r).QueuePanelJob(r, store.PanelJob{UserID: models.CurrentUser(r).ID, Kind: kind, Resource: "registry", Argument: arg, Label: label, Href: "/registry/builtin?tab=images"}); err != nil {
		return web.Invalid("registry", err.Error())
	}
	return web.RedirectRoute("registry.builtin")
}
