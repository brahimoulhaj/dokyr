package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"panel/internal/brand"
)

var inlineScriptRe = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// pageCSP is the policy of the web app's page: its own files only, plus the inline
// scripts index.html itself carries (the theme applied before first paint), by hash.
// Styles may be inline: the terminal and the charts set them from code.
// Forms go to the panel itself, and to GitHub: creating a GitHub App (for a Git
// connection or for GitHub sign-in) posts its manifest there.
func pageCSP(index []byte) string {
	scripts := "script-src 'self'"
	for _, m := range inlineScriptRe.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return "default-src 'self'; " + scripts + "; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; " +
		"font-src 'self' data:; media-src 'self' data: blob:; worker-src 'self' blob:; connect-src 'self'; " +
		"object-src 'none'; base-uri 'self'; form-action 'self' https://github.com; frame-ancestors 'none'"
}

// spa serves the embedded web app. Unknown paths fall back to index.html so that
// client-side routes survive a page reload.
func (s *Server) spa() http.Handler {
	files := http.FileServerFS(s.web)
	compressed := gzipAssets{web: s.web}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && !strings.HasPrefix(path.Base(name), ".") {
			if info, err := fs.Stat(s.web, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") { // content-hashed by Vite
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					if compressed.serve(w, r, name) {
						return
					}
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		if path.Ext(name) != "" { // a missing file, not a client-side route
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(s.web, "index.html")
		if err != nil {
			http.Error(w, brand.Name+": the web app is not built into this binary. Run `make web` and rebuild.",
				http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", pageCSP(index))
		w.Write(index)
	})
}

// gzipAssets keeps the text files of assets/ compressed in memory, each made on its first
// request. Their names carry a hash of their content, so a copy never goes stale, and only
// files of the embedded web app get one, so their number is fixed.
type gzipAssets struct {
	web   fs.FS
	files sync.Map // name -> func() []byte
}

// compressible are the types worth it; fonts and images are compressed already.
var compressible = map[string]bool{".js": true, ".css": true, ".svg": true, ".json": true, ".wasm": true}

// serve answers with the compressed copy and reports whether it did. A request for a part
// of the file, or from a client that takes no gzip, is left to the plain file.
func (g *gzipAssets) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	ext := path.Ext(name)
	if !compressible[ext] {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Values("Accept-Encoding")) {
		return false
	}
	load, _ := g.files.LoadOrStore(name, sync.OnceValue(func() []byte { return gzipFile(g.web, name) }))
	body := load.(func() []byte)()
	if body == nil {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", mime.TypeByExtension(ext))
	h.Set("Content-Encoding", "gzip")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
	return true
}

// gzipFile is nil when the file cannot be read or does not get smaller.
func gzipFile(web fs.FS, name string) []byte {
	plain, err := fs.ReadFile(web, name)
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(plain); err != nil || zw.Close() != nil || out.Len() >= len(plain) {
		return nil
	}
	return out.Bytes()
}

// acceptsGzip reads Accept-Encoding: gzip is named, or * is, and not with q=0.
func acceptsGzip(headers []string) bool {
	star := false
	for _, part := range strings.Split(strings.Join(headers, ","), ",") {
		coding, params, _ := strings.Cut(part, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != "gzip" && coding != "*" {
			continue
		}
		key, value, _ := strings.Cut(params, "=")
		q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		ok := !strings.EqualFold(strings.TrimSpace(key), "q") || err != nil || q > 0
		if coding == "gzip" {
			return ok
		}
		star = ok
	}
	return star
}
