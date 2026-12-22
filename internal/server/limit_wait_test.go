package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestJobShowsLimitWait: a job waits when GitLab limits requests and says so
// while it waits. Pages that answer at once do not wait for long (#202).
func TestJobShowsLimitWait(t *testing.T) {
	clearGitLabEnv(t)
	var retryAfter atomic.Value // sent once, then "" again
	retryAfter.Store("")
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v4/version" {
			if v := retryAfter.Swap("").(string); v != "" {
				w.Header().Set("Retry-After", v)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = io.WriteString(w, `{"version":"19.5.5"}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v4/projects/") && strings.Count(r.URL.Path, "/") <= 5 && !strings.HasSuffix(r.URL.Path, "/issues") {
			_, _ = io.WriteString(w, `{"id":5,"path_with_namespace":"g/p","created_at":"2024-01-01T00:00:00Z"}`)
			return
		}
		if r.URL.Path == "/api/v4/user" {
			_, _ = io.WriteString(w, `{"id":1}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(gl.Close)

	root := t.TempDir()
	addReadyProject(t, root, "a", fmt.Sprintf("  base_url: %s\n  project: g/p\n", gl.URL))
	dir := filepath.Join(root, "a")
	srv, err := New(root, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	const text = "GitLab limits requests: waiting 1s, then going on"

	retryAfter.Store("1")
	if code, body := postRun(srv, "/api/migrate/execute", "a"); code != http.StatusOK {
		t.Fatalf("execute: %d %s", code, body)
	}
	seen := false
	for deadline := time.Now().Add(5 * time.Second); !seen && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		seen = srv.Jobs.Latest(dir).Waiting == text
	}
	job := waitForJob(t, srv, dir)
	if !seen || job.Waiting != "" {
		t.Errorf("waiting shown during the wait: %v, after the job: %q", seen, job.Waiting)
	}
	if log := strings.Join(job.Log, "\n"); !strings.Contains(log, text) {
		t.Errorf("job log does not show the wait:\n%s", log)
	}

	retryAfter.Store("60")
	start := time.Now()
	_, body := postRun(srv, "/api/test/gitlab", "a")
	if !strings.Contains(body, "GitLab limits requests and asks to wait 1m0s") || time.Since(start) > 5*time.Second {
		t.Errorf("connection test after %s: %s", time.Since(start), body)
	}
}
