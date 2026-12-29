package api

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPACompressesAssets(t *testing.T) {
	script := strings.Repeat("export const answer = 42;\n", 200)
	s := &Server{web: fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>")},
		"assets/app-1.js":      {Data: []byte(script)},
		"assets/tiny-1.js":     {Data: []byte("1")},
		"assets/font-1.woff2":  {Data: []byte(script)},
		"theme-not-hashed.css": {Data: []byte(script)},
	}}
	h := s.spa()
	get := func(method, target, accept, byteRange string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		if accept != "" {
			r.Header.Set("Accept-Encoding", accept)
		}
		if byteRange != "" {
			r.Header.Set("Range", byteRange)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	for range 2 { // the second answer comes from memory
		w := get("GET", "/assets/app-1.js", "gzip, deflate, br", "")
		if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" ||
			!strings.Contains(w.Header().Get("Content-Type"), "javascript") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("compressed: %d %v", w.Code, w.Header())
		}
		if w.Body.Len() >= len(script) {
			t.Fatalf("%d bytes, the file has %d", w.Body.Len(), len(script))
		}
		zr, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		if body, err := io.ReadAll(zr); err != nil || string(body) != script {
			t.Fatalf("content differs: %v", err)
		}
	}
	if w := get("HEAD", "/assets/app-1.js", "gzip", ""); w.Body.Len() != 0 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("HEAD: %d bytes, %v", w.Body.Len(), w.Header())
	}

	// Plain: a client without gzip, a part of the file, and files that gain nothing.
	for _, c := range []struct{ target, accept, byteRange string }{
		{"/assets/app-1.js", "", ""},
		{"/assets/app-1.js", "br, gzip;q=0", ""},
		{"/assets/app-1.js", "gzip", "bytes=0-9"},
		{"/assets/tiny-1.js", "gzip", ""},
		{"/assets/font-1.woff2", "gzip", ""},
		{"/theme-not-hashed.css", "gzip", ""},
		{"/", "gzip", ""},
	} {
		if w := get("GET", c.target, c.accept, c.byteRange); w.Code/100 != 2 || w.Header().Get("Content-Encoding") != "" || w.Body.Len() == 0 {
			t.Errorf("%+v: %d %v", c, w.Code, w.Header())
		}
	}
}

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"": false, "br": false, "gzip": true, "GZIP;q=0.5": true, "deflate, gzip": true, "*": true,
		"gzip;q=0": false, "gzip; q=0.0": false, "*;q=0": false, "gzip;q=0, *": false,
	} {
		if got := acceptsGzip([]string{header}); got != want {
			t.Errorf("%q: %v", header, got)
		}
	}
}
