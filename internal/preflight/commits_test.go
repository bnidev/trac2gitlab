package preflight

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

func TestCheckCommits(t *testing.T) {
	hg := func(i int) string { return fmt.Sprintf("%040x", i+1) }
	git := func(i int) string { return fmt.Sprintf("%012x%028d", i+1, 0) }
	for _, tc := range []struct {
		name     string
		used     int // of 2000 mapped commits
		status   func(sha string) int
		want     string // in the notice, "" for none
		requests int64
	}{
		{"all there", 3, func(string) int { return 200 }, "", 3},
		{"one missing", 3, func(sha string) int {
			if sha == git(1) {
				return 404
			}
			return 200
		}, "(1 of 3): 000000000002. ", 3},
		{"empty repository", 1200, func(string) int { return 404 }, "(500 of 500 checked, 1200 in total): 000000000001,", 500},
		{"no answer", 1, func(string) int { return 403 }, "could not look up", 1},
		{"nothing used", 0, func(string) int { return 404 }, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status(strings.TrimPrefix(r.URL.Path, "/api/v4/projects/1/repository/commits/")))
				_, _ = w.Write([]byte(`{}`))
			}))
			t.Cleanup(srv.Close)
			cfg := &config.Config{}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			cfg.ExportOptions.ExportDir = t.TempDir()
			cfg.References.Enabled = true
			cfg.References.ChangesetsFile = filepath.Join(t.TempDir(), "c.json")
			var pairs, text []string
			for i := range 2000 {
				pairs = append(pairs, fmt.Sprintf("%q:%q", hg(i), git(i)))
				if i < tc.used {
					text = append(text, "changeset:"+hg(i))
				}
			}
			tickets := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
			for path, data := range map[string]string{
				cfg.References.ChangesetsFile:           `{"changesets":{` + strings.Join(pairs, ",") + `}}`,
				filepath.Join(tickets, "ticket-1.json"): fmt.Sprintf(`{"ID":1,"Attributes":{"description":%q}}`, strings.Join(text, " ")),
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			checkCommits(report, client, 1, cfg)
			if got := requests.Load(); got != tc.requests {
				t.Errorf("%d requests, want %d", got, tc.requests)
			}
			detail := strings.Join(report.Warnings, "")
			if len(report.Failures) > 0 || (detail == "") != (tc.want == "") || !strings.Contains(detail, tc.want) {
				t.Errorf("warnings %q, errors %q; want %q", report.Warnings, report.Errors(), tc.want)
			}
		})
	}
}
