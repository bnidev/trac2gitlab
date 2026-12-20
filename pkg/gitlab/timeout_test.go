package gitlab

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/httpx"
)

func TestHungGitLabFailsNamingServer(t *testing.T) {
	limit := 200 * time.Millisecond
	old := transport
	transport = httpx.NewTransport(httpx.Limits{Connect: time.Second, ResponseHeader: limit, Stall: limit})
	t.Cleanup(func() { transport = old })

	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-done:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(done); srv.Close() })

	tests := []struct {
		name     string
		htaccess string
	}{
		{"token only", ""},
		{"behind htaccess", "gate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("took %s, want about %s", elapsed, limit)
			}
		})
	}
}
