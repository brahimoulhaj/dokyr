package storage

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"app/internal/store"
)

func TestConnectionRejectsCorruptDownloadAndCleansUp(t *testing.T) {
	var deleted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
		case http.MethodPut:
			io.Copy(io.Discard, r.Body)
		case http.MethodGet:
			w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
			w.Header().Set("Content-Length", "5")
			io.WriteString(w, "wrong")
		case http.MethodDelete:
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer srv.Close()
	err := Test(t.Context(), store.S3Input{S3Connection: store.S3Connection{Endpoint: strings.TrimPrefix(srv.URL, "http://"), Region: "us-east-1", Bucket: "panel", PathStyle: true, AccessKey: "test"}, SecretKey: "test"})
	if err == nil || !strings.Contains(err.Error(), "downloaded contents differ") {
		t.Fatalf("expected content mismatch, got %v", err)
	}
	if !deleted.Load() {
		t.Fatal("test object left behind")
	}
}
