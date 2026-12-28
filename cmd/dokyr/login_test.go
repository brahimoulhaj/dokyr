package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The login command ends, and its server with it, as soon as it has the browser's answer.
// The browser must have its page by then.
func TestCallbackPageArrivesBeforeTheServerCloses(t *testing.T) {
	for query, want := range map[string]callback{
		"code=the-code":       {code: "the-code"},
		"error=access_denied": {err: "access_denied"},
	} {
		title := "Signed in"
		if want.err != "" {
			title = "Sign-in denied"
		}
		for range 200 {
			result := make(chan callback, 1)
			srv := httptest.NewServer(callbackHandler("the-state", "Dokyr", result))
			closed := make(chan callback, 1)
			go func() {
				got := <-result
				_ = srv.Config.Close()
				closed <- got
			}()
			client := &http.Client{Transport: &http.Transport{}}
			res, err := client.Get(srv.URL + "/callback?state=the-state&" + query)
			if err != nil {
				t.Fatalf("%s: no page: %v", query, err)
			}
			page, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil || res.StatusCode != http.StatusOK || !strings.HasSuffix(string(page), "</html>") || !strings.Contains(string(page), title) {
				t.Fatalf("%s: %d %q %v", query, res.StatusCode, page, err)
			}
			if got := <-closed; got != want {
				t.Fatalf("%s: result = %+v", query, got)
			}
			client.CloseIdleConnections()
			srv.Close()
		}
	}
}
