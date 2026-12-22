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

// Without an author to change there is no script, in the CLI and in the wizard.
// Both say why. The CLI says it on stderr, because stdout goes into a shell.
func TestPatchWithoutRows(t *testing.T) {
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/projects/g/p", "/api/v4/projects/5":
			_, _ = w.Write([]byte(`{"id":5,"path_with_namespace":"g/p","web_url":"http://gitlab.test/g/p"}`))
		case "/api/v4/projects/5/members/all", "/api/v4/users":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gl.Close)

	const (
		notMapped = "no author of an issue or comment is mapped to an existing GitLab user"
		noContent = "no exported ticket with a reporter and no imported comment"
		ticket    = `{"ID":1,"Attributes":{"reporter":"bob"}}`
		note      = `{"notes":[{"note_id":3,"author":"bob"}]}`
	)
	for _, tc := range []struct {
		name, users, ticket, notes string
		reason                     string
		unresolved                 []string
	}{
		{"unresolved", "users:\n  bob: {trac_username: bob, action: unresolved}\n", ticket, note, notMapped, []string{"issue #1 (bob)", "note #3 (bob)"}},
		{"not in the mapping", "users:\n  zoe: {trac_username: zoe, action: unresolved}\n", ticket, "", notMapped, []string{"issue #1 (bob)"}},
		{"no such GitLab user", "users:\n  bob: {trac_username: bob, gitlab: gone}\n", ticket, "", notMapped, []string{"issue #1 (bob)"}},
		{"no authors at all", "users:\n  zoe: {trac_username: zoe, action: unresolved}\n", `{"ID":1,"Attributes":{"reporter":""}}`, "", noContent, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			for name, body := range map[string]string{
				"migration.yaml":       "gitlab:\n  base_url: " + gl.URL + "\n  project: g/p\n",
				".env":                 "GITLAB_TOKEN=glpat-test\n",
				"mappings/users.yaml":  tc.users,
				"data/tickets/1.json":  tc.ticket,
				"data/trac-notes.json": tc.notes,
			} {
				if body == "" {
					continue
				}
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := config.LoadProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			srv, err := server.New(root, nil)
			if err != nil {
				t.Fatal(err)
			}

			for _, apply := range []string{"false", "true"} {
				cmd := patchCmd(&app.AppContext{Config: &cfg, ProjectDir: dir})
				var stdout, stderr bytes.Buffer
				cmd.SetOut(&stdout)
				cmd.SetErr(&stderr)
				cmd.SetArgs([]string{"--apply=" + apply})
				if err := cmd.Execute(); err != nil {
					t.Fatalf("cli: %v", err)
				}
				if stdout.Len() != 0 {
					t.Errorf("cli: stdout must be empty, got\n%s", stdout.String())
				}

				req := httptest.NewRequest("GET", "/api/patch?project=demo&container=gitlab&apply="+apply, nil)
				req.Host = "127.0.0.1:8080"
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, req)
				var body struct {
					Shell, Reason string
					Unresolved    []string
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("wizard status %d: %s", rec.Code, rec.Body.String())
				}
				if body.Shell != "" || !strings.Contains(body.Reason, tc.reason) || len(body.Unresolved) != len(tc.unresolved) {
					t.Errorf("wizard: %+v, want no script and the reason %q", body, tc.reason)
				}
				for _, want := range append([]string{tc.reason}, tc.unresolved...) {
					if !strings.Contains(stderr.String(), want) {
						t.Errorf("cli: stderr %q lacks %q", stderr.String(), want)
					}
				}
			}
		})
	}
}
