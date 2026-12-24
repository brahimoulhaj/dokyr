package database

import (
	"fmt"
	"strconv"
	"strings"
)

// Image is what the reference of an official database image says about a server.
type Image struct {
	Engine string
	Major  int  // 0 when its tag does not say
	Vector bool // PostgreSQL with pgvector
}

// ReadImage recognises the images a managed instance can take over from. ok is false for
// any other: a build with extensions of its own (PostGIS) is not one it can replace.
func ReadImage(ref string) (image Image, ok bool) {
	ref, _, _ = strings.Cut(strings.TrimSpace(ref), "@")
	ref = strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "library/")
	repo, tag, _ := strings.Cut(ref, ":")
	switch repo {
	case "postgres", "redis":
		image.Engine = repo
	case "pgvector/pgvector":
		image.Engine, image.Vector = "postgres", true
		// pg18, pg18-trixie, 0.8.1-pg18-trixie: the number that counts is PostgreSQL's.
		_, tag, _ = strings.Cut("-"+tag, "-pg")
	default:
		return Image{}, false
	}
	digits := tag
	if i := strings.IndexFunc(tag, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		digits = tag[:i]
	}
	image.Major, _ = strconv.Atoi(digits)
	return image, true
}

// CopyOffer is how another server's database would become a managed one: the values to
// start from.
type CopyOffer struct {
	Engine       string   `json:"engine"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`   // the source's major version; "" when its image does not say
	Suggested    string   `json:"suggested"` // the closest of Versions; "" leaves it to the copy
	Versions     []string `json:"versions"`  // what it can be copied into
	DatabaseName string   `json:"database_name"`
	Username     string   `json:"username"`
}

// Offer says how a database running image can be copied, nil when it cannot. taken tells
// which instance names are in use.
func Offer(image, name, databaseName, username string, taken func(string) bool) *CopyOffer {
	from, ok := ReadImage(image)
	if !ok {
		return nil
	}
	out := &CopyOffer{Engine: from.Engine, Versions: []string{}}
	for _, e := range Engines() {
		if e.ID != from.Engine {
			continue
		}
		for _, v := range e.Versions {
			// Without pgvector, tables that use it could not be loaded.
			if major, vector := postgresVersion(v); major >= from.Major && (vector || !from.Vector) {
				out.Versions = append(out.Versions, v)
			}
		}
	}
	if len(out.Versions) == 0 {
		return nil
	}
	if from.Major > 0 {
		out.Version = strconv.Itoa(from.Major)
		out.Suggested = closest(from.Engine, from.Major, from.Vector)
	}
	name, out.DatabaseName, out.Username = SuggestInstance(name, databaseName, username)
	if from.Engine == "redis" {
		out.DatabaseName, out.Username = redisDatabase, redisUser
	}
	out.Name = name
	for i := 2; taken(out.Name); i++ {
		out.Name = fmt.Sprintf("%s-%d", name[:min(len(name), 44)], i)
	}
	return out
}

// closest is the oldest supported version that can hold the data of major, "" if none.
func closest(engine string, major int, vector bool) string {
	best, bestMajor := "", 0
	for _, e := range Engines() {
		if e.ID != engine {
			continue
		}
		for _, v := range e.Versions {
			if n, with := postgresVersion(v); n >= major && with == vector && (best == "" || n < bestMajor) {
				best, bestMajor = v, n
			}
		}
	}
	return best
}
