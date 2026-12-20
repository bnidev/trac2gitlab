package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// TestPreflightOnlyCountsForItsSettings guards the execute gate: a verdict for
// one GitLab project, token or Trac must not unlock writing with another.
func TestPreflightOnlyCountsForItsSettings(t *testing.T) {
	for _, tc := range []struct{ name, put string }{
		{"other GitLab project", `{"gitlabProject":"group/other"}`},
		{"other token", `{"gitlabToken":"another"}`},
		{"other Trac", `{"tracBaseUrl":"http://127.0.0.1:2"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITLAB_TOKEN", "")
			_ = os.Unsetenv("GITLAB_TOKEN")
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			if err := os.MkdirAll(filepath.Join(dir, "reports"), 0755); err != nil {
				t.Fatal(err)
			}
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("migration.yaml", "trac:\n  base_url: http://127.0.0.1:1\n  rpc_path: /xmlrpc\ngitlab:\n  base_url: http://127.0.0.1:1\n  api_path: /api/v4\n  project: group/proj\n")
			write(".env", "GITLAB_TOKEN=first\n")
			cfg, err := config.LoadProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(PreflightResult{Verdict: "READY", Settings: preflightSettings(&cfg)})
			write("reports/preflight.json", string(raw))
			write("reports/preflight.md", "STATUS: READY\n")

			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			do := func(method, path, body string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, newRequest(method, path+"?project=demo", strings.NewReader(body)))
				return rec
			}
			verdict := func() any {
				var got map[string]any
				if err := json.Unmarshal(do("GET", "/api/preflight", "").Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				return got["verdict"]
			}
			if got := verdict(); got != "READY" {
				t.Fatalf("verdict before the change = %v, want READY", got)
			}
			if rec := do("PUT", "/api/project/connection", tc.put); rec.Code != http.StatusOK {
				t.Fatalf("save status %d: %s", rec.Code, rec.Body.String())
			}
			if got := verdict(); got != outdated {
				t.Fatalf("verdict after the change = %v, want %s", got, outdated)
			}
			rec := do("POST", "/api/migrate/execute", `{"confirm":true}`)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "run preflight again") {
				t.Fatalf("execute status %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
