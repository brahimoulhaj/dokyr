package database

import (
	"fmt"
	"strconv"
	"strings"
)

// Image is what the reference of an official database image says about a server.
type Image struct {
	Engine string
	// Release orders the engine's versions: 16 for PostgreSQL 16, 804 for MySQL 8.4. It is
	// 0 when the tag does not say.
	Release int
	Vector  bool // PostgreSQL with pgvector
}

// ReadImage recognises the images a managed instance can take over from. ok is false for
// any other: a build with extensions of its own (PostGIS) is not one it can replace.
func ReadImage(ref string) (image Image, ok bool) {
	ref, _, _ = strings.Cut(strings.TrimSpace(ref), "@")
	ref = strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "library/")
	repo, tag, _ := strings.Cut(ref, ":")
	switch repo {
	case "postgres", "redis", "mysql", "mariadb":
		image.Engine = repo
	case "pgvector/pgvector":
		image.Engine, image.Vector = "postgres", true
		// pg18, pg18-trixie, 0.8.1-pg18-trixie: the number that counts is PostgreSQL's.
		_, tag, _ = strings.Cut("-"+tag, "-pg")
	default:
		return Image{}, false
	}
	major, rest := leadingNumber(tag)
	image.Release = major
	if isMySQL(image.Engine) && major > 0 {
		if after, ok := strings.CutPrefix(rest, "."); ok {
			minor, _ := leadingNumber(after)
			image.Release = release(major, minor)
		} else {
			image.Release = newestOf(image.Engine, major)
		}
	}
	return image, true
}

func leadingNumber(s string) (n int, rest string) {
	i := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	if i < 0 {
		i = len(s)
	}
	n, _ = strconv.Atoi(s[:i])
	return n, s[i:]
}

// release is the number of a MySQL or MariaDB version, whose lines have a minor number.
func release(major, minor int) int { return major*100 + minor }

// engineRelease is the release of one of Engines' versions, and whether it has pgvector.
func engineRelease(engine, version string) (n int, vector bool) {
	if !isMySQL(engine) {
		return postgresVersion(version) // Redis's are a number too
	}
	major, rest := leadingNumber(version)
	minor, _ := leadingNumber(strings.TrimPrefix(rest, "."))
	return release(major, minor), false
}

// newestOf is what a tag with a major number only stands for: mariadb:11 is 11.8.
func newestOf(engine string, major int) int {
	newest := release(major, 0)
	for _, e := range Engines() {
		if e.ID != engine {
			continue
		}
		for _, v := range e.Versions {
			if n, _ := engineRelease(engine, v); n/100 == major {
				newest = max(newest, n)
			}
		}
	}
	return newest
}

// CopyOffer is how another server's database would become a managed one: the values to
// start from.
type CopyOffer struct {
	Engine       string   `json:"engine"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`   // the source's version; "" when its image does not say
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
			if n, vector := engineRelease(e.ID, v); n >= from.Release && (vector || !from.Vector) {
				out.Versions = append(out.Versions, v)
			}
		}
	}
	if len(out.Versions) == 0 {
		return nil
	}
	if from.Release > 0 {
		out.Version = strconv.Itoa(from.Release)
		if isMySQL(from.Engine) {
			out.Version = fmt.Sprintf("%d.%d", from.Release/100, from.Release%100)
		}
		out.Suggested = closest(from.Engine, from.Release, from.Vector)
	}
	name, out.DatabaseName, out.Username = SuggestInstance(from.Engine, name, databaseName, username)
	if from.Engine == "redis" {
		out.DatabaseName, out.Username = redisDatabase, redisUser
	}
	out.Name = name
	for i := 2; taken(out.Name); i++ {
		out.Name = fmt.Sprintf("%s-%d", name[:min(len(name), 44)], i)
	}
	return out
}

// closest is the oldest supported version that can hold the data of from, "" if none.
func closest(engine string, from int, vector bool) string {
	best, bestRelease := "", 0
	for _, e := range Engines() {
		if e.ID != engine {
			continue
		}
		for _, v := range e.Versions {
			if n, with := engineRelease(engine, v); n >= from && with == vector && (best == "" || n < bestRelease) {
				best, bestRelease = v, n
			}
		}
	}
	return best
}
