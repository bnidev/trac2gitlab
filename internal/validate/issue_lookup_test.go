package validate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// A lookup that fails is not reported as a missing issue.
func TestRunNamesTheCauseOfAFailedIssueLookup(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		want, absent string
	}{
		{"not found", http.StatusNotFound, "issue #1 not found", "look up issue"},
		{"forbidden", http.StatusForbidden, "look up issue #1: ", "issue #1 not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v4/projects/1":
					_, _ = io.WriteString(w, `{"id":1}`)
				case "/api/v4/projects/1/issues/1":
					http.Error(w, `{"message":"no access today"}`, tc.status)
				default:
					_, _ = io.WriteString(w, `[]`)
				}
			}))
			t.Cleanup(srv.Close)
			dir := t.TempDir()
			cfg := &config.Config{ProjectDir: dir}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
			cfg.ExportOptions.ExportDir = dir
			if err := os.Mkdir(filepath.Join(dir, "tickets"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "tickets", "ticket-1.json"), []byte(`{"ID":1,"TimeCreated":"2022-01-01T10:00:00Z"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report, err := Run(client, cfg)
			if err != nil {
				t.Fatal(err)
			}
			failed := strings.Join(report.Errors, "\n")
			if report.Issues.Failed != 1 || !strings.Contains(failed, tc.want) || strings.Contains(failed, tc.absent) {
				t.Fatalf("failed %d, errors %q", report.Issues.Failed, failed)
			}
			if tc.status != http.StatusNotFound && !strings.Contains(failed, "no access today") {
				t.Fatalf("errors %q do not name the cause", failed)
			}
		})
	}
}
