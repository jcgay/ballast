// Package testdaemon serves a fake Docker daemon for tests.
package testdaemon

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

var versionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

// New starts a daemon answering /_ping with Api-Version: api, and each route
// (path without version prefix, e.g. "/system/df") with its JSON body. Other
// paths get 404. It returns the daemon URL, usable as a tcp:// host after
// replacing the scheme.
func New(t *testing.T, api string, routes map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(handler(api, routes))
	t.Cleanup(srv.Close)
	return srv.URL
}

// NewTLS is New over HTTPS, with a certificate no client trusts.
func NewTLS(t *testing.T, api string, routes map[string]string) string {
	t.Helper()
	srv := httptest.NewTLSServer(handler(api, routes))
	t.Cleanup(srv.Close)
	return srv.URL
}

func handler(api string, routes map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", api)
		if r.URL.Path == "/_ping" {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("OK"))
			return
		}
		body, ok := routes[versionPrefix.ReplaceAllString(r.URL.Path, "")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
}
