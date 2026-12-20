package gitlab

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/httpx"
)

func TestHungGitLabFailsNamingServer(t *testing.T) {
	const limit = 200 * time.Millisecond
	tests := []struct {
		name     string
		htaccess string
		limits   httpx.Limits
	}{
		{"header limit, token only", "", httpx.Limits{Connect: time.Second, ResponseHeader: limit, Stall: 10 * time.Second}},
		{"header limit, behind htaccess", "gate", httpx.Limits{Connect: time.Second, ResponseHeader: limit, Stall: 10 * time.Second}},
		// The stall limit fails with a network timeout. The GitLab library
		// must not see it as retryable, or it would send a create twice.
		{"stall limit", "", httpx.Limits{Connect: time.Second, ResponseHeader: 10 * time.Second, Stall: limit}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			old := transport
			transport = httpx.NewTransport(tt.limits)
			t.Cleanup(func() { transport = old })

			var requests atomic.Int32
			done := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				select {
				case <-done:
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(func() { close(done); srv.Close() })

			var cfg config.Config
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			cfg.GitLab.Token = "test-token"
			cfg.GitLab.HtaccessUser, cfg.GitLab.HtaccessPass = tt.htaccess, "pass"
			client, err := NewGitLabClient(&cfg)
			if err != nil {
				t.Fatal(err)
			}

			start := time.Now()
			_, err = client.GetVersion()
			if err == nil {
				t.Fatal("expected an error from a GitLab server that never answers")
			}
			t.Logf("error: %v", err)
			if host := strings.TrimPrefix(srv.URL, "http://"); !strings.Contains(err.Error(), host) {
				t.Errorf("error %q does not name the server %s", err, host)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("server got %d requests, want 1 (no retry)", n)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("took %s, want about %s", elapsed, limit)
			}
		})
	}
}
