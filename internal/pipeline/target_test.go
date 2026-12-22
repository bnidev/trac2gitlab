package pipeline

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/preflight"
)

// Preflight must check the GitLab project that execute writes to, however
// project and project_id are set (#150).
func TestPreflightAndExecuteUseTheSameProject(t *testing.T) {
	const differ = "project_id 1 (team/a) and project team/b (ID 2) are different GitLab projects"
	for _, tc := range []struct {
		name, yaml, envPath, envID string
		want                       int
		wantErr                    string
	}{
		{name: "path", yaml: "  project: team/b\n", want: 2},
		{name: "ID, project left out", yaml: "  project_id: 1\n", want: 1},
		{name: "ID, project from init", yaml: "  project: group/project\n  project_id: 1\n", want: 1},
		{name: "ID in the environment, project from init", yaml: "  project: group/project\n", envID: "1", want: 1},
		{name: "both, same project", yaml: "  project: team/a\n  project_id: 1\n", want: 1},
		{name: "both, old path of the same project", yaml: "  project: team/old\n  project_id: 1\n", want: 1},
		{name: "both, different", yaml: "  project: team/b\n  project_id: 1\n", wantErr: differ},
		{name: "ID in the environment, different", yaml: "  project: team/b\n", envID: "1", wantErr: differ},
		{name: "path in the environment, different", yaml: "  project_id: 1\n", envPath: "team/b", wantErr: differ},
		{name: "both, unknown path", yaml: "  project: team/none\n  project_id: 1\n", wantErr: "team/none"},
		{name: "none", yaml: "  project: \"\"\n", wantErr: "is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.EscapedPath() {
				case "/api/v4/projects/1", "/api/v4/projects/team%2Fa", "/api/v4/projects/team%2Fold":
					_, _ = io.WriteString(w, `{"id":1,"path_with_namespace":"team/a"}`)
				case "/api/v4/projects/2", "/api/v4/projects/team%2Fb":
					_, _ = io.WriteString(w, `{"id":2,"path_with_namespace":"team/b"}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			t.Setenv("GITLAB_URL", srv.URL)
			t.Setenv("GITLAB_TOKEN", "x")
			t.Setenv("TRAC_URL", srv.URL)
			t.Setenv("GITLAB_PROJECT", tc.envPath)
			t.Setenv("GITLAB_PROJECT_ID", tc.envID)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte("gitlab:\n"+tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.LoadProject(dir)
			if err != nil {
				t.Fatal(err)
			}

			report := preflight.Run(&cfg)
			target, err := ResolveTarget(&cfg)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("execute: %v, want %q", err, tc.wantErr)
				}
				if failed := strings.Join(report.Errors(), "\n"); report.GitLabOK || !strings.Contains(failed, tc.wantErr) {
					t.Errorf("preflight errors %q, want %q", failed, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.GitLab.ProjectID != tc.want || report.Target != target {
				t.Errorf("execute uses project %d (%s), preflight %s, want %d", cfg.GitLab.ProjectID, target, report.Target, tc.want)
			}
		})
	}
}
