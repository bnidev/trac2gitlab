package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/app"
	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/server"
)

// TestPatchWizardMatchesCLI guards that the wizard's Patch step hands out the
// same script as `trac2gitlab patch` for the same options, so a user never has
// to edit what the wizard generated.
func TestPatchWizardMatchesCLI(t *testing.T) {
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/projects/g/p", "/api/v4/projects/5":
			_, _ = w.Write([]byte(`{"id":5,"path_with_namespace":"g/p","web_url":"http://gitlab.test/g/p"}`))
		case "/api/v4/projects/5/members/all":
			_, _ = w.Write([]byte(`[{"id":11,"username":"alice"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gl.Close)

	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	files := map[string]string{
		"migration.yaml":       "gitlab:\n  base_url: " + gl.URL + "\n  project: g/p\n",
		".env":                 "GITLAB_TOKEN=glpat-test\n",
		"mappings/users.yaml":  "users:\n    a@x.test:\n        trac_email: a@x.test\n        gitlab: alice\n",
		"data/tickets/1.json":  `{"ID":1,"Attributes":{"reporter":"a@x.test"}}`,
		"data/tickets/2.json":  `{"ID":2,"Attributes":{"reporter":"nobody@x.test"}}`,
		"data/trac-notes.json": `{"notes":[]}`,
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := server.New(root, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		args  []string // CLI flags
		query string   // the wizard's /api/patch query, as app.js sends it
	}{
		{"docker default", nil, "apply=false&container=gitlab"},
		{"docker named", []string{"--container", "gitlab-ce"}, "apply=false&container=gitlab-ce"},
		{"docker apply", []string{"--apply"}, "apply=true&container=gitlab"},
		{"host", []string{"--omnibus"}, "apply=false&omnibus=true&container=gitlab"},
		{"host apply", []string{"--omnibus", "--apply"}, "apply=true&omnibus=true&container=gitlab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.LoadProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			cmd := patchCmd(&app.AppContext{Config: &cfg, ProjectDir: dir})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("cli: %v", err)
			}

			req := httptest.NewRequest("GET", "/api/patch?project=demo&"+tc.query, nil)
			req.Host = "127.0.0.1:8080"
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("wizard status %d: %s", rec.Code, rec.Body.String())
			}
			var body struct {
				Shell string `json:"shell"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}

			if body.Shell != out.String() {
				t.Fatalf("wizard and CLI scripts differ\nwizard:\n%s\ncli:\n%s", body.Shell, out.String())
			}
			if !strings.Contains(body.Shell, `"iid":1`) {
				t.Fatalf("script lacks the mapped issue:\n%s", body.Shell)
			}
			host := strings.Contains(tc.query, "omnibus=true")
			if hasDocker := strings.Contains(body.Shell, "docker"); hasDocker == host {
				t.Fatalf("docker in script = %v for host=%v:\n%s", hasDocker, host, body.Shell)
			}
		})
	}
}
