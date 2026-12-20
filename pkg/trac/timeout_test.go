package trac

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/httpx"
)

func TestHungTracFailsNamingServer(t *testing.T) {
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

	var cfg config.Config
	cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
	cfg.Trac.Username, cfg.Trac.Password = "user", "pass" // goes through basic auth
	client, err := NewTracClient(&cfg)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	_, err = client.CheckPluginVersion()
	if err == nil {
		t.Fatal("expected an error from a Trac server that never answers")
	}
	t.Logf("error: %v", err)
	if host := strings.TrimPrefix(srv.URL, "http://"); !strings.Contains(err.Error(), host) {
		t.Errorf("error %q does not name the server %s", err, host)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("took %s, want about %s", elapsed, limit)
	}
}
