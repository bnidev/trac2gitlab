package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGitLabAdmin answers the two calls email matching makes: who the token
// belongs to, and a user search by email.
func fakeGitLabAdmin(t *testing.T, admin bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v4/user":
			if admin {
				_, _ = w.Write([]byte(`{"id":1,"username":"root","is_admin":true}`))
			} else {
				_, _ = w.Write([]byte(`{"id":2,"username":"owner","is_admin":false}`))
			}
		case r.URL.Path == "/api/v4/users" && r.URL.Query().Get("search") == "jdoe@x.test":
			_, _ = w.Write([]byte(`[{"id":11,"username":"alice","email":"jdoe@x.test"}]`))
		case r.URL.Path == "/api/v4/users":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newDiscoverProject(t *testing.T, gitlabYAML, env string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(dir, "data", "tickets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte("export_options:\n  export_dir: data\n"+gitlabYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if env != "" {
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tickets := map[string]string{
		"ticket-1.json": `{"ID":1,"Attributes":{"reporter":"jdoe@x.test","owner":"kamper@x.test","description":"x","status":"closed"},"Comments":[],"Attachments":[]}`,
	}
	for name, body := range tickets {
		if err := os.WriteFile(filepath.Join(dir, "data", "tickets", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return srv, dir
}

func TestDiscoverRunMatchesByEmail(t *testing.T) {
	gl := fakeGitLabAdmin(t, true)
	srv, dir := newDiscoverProject(t, "gitlab:\n  base_url: "+gl.URL+"\n  project: g/p\n", "GITLAB_TOKEN=glpat-test\n")

	code, body := serve(t, srv, "POST", "/api/discover/run?project=demo&matchGitlab=true", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body["email_matched"] != float64(1) {
		t.Fatalf("email_matched = %v, want 1", body["email_matched"])
	}
	raw, err := os.ReadFile(filepath.Join(dir, "mappings", "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "gitlab: alice") || !strings.Contains(text, "confidence: email") {
		t.Errorf("the match must be written as a filled-in entry:\n%s", text)
	}
	if strings.Count(text, "action: unresolved") != 1 {
		t.Errorf("only the unmatched author stays unresolved:\n%s", text)
	}
}

func TestDiscoverRunWithoutTheFlagStaysOffline(t *testing.T) {
	// base_url is a closed port: a network attempt would fail the request.
	srv, dir := newDiscoverProject(t, "gitlab:\n  base_url: http://127.0.0.1:1\n  project: g/p\n", "GITLAB_TOKEN=glpat-test\n")
	code, body := serve(t, srv, "POST", "/api/discover/run?project=demo", "")
	if code != http.StatusOK || body["email_matched"] != float64(0) {
		t.Fatalf("plain discover must not touch GitLab: %d %v", code, body)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "mappings", "users.yaml"))
	if strings.Contains(string(raw), "confidence: email") {
		t.Errorf("nothing may be matched without the flag:\n%s", raw)
	}
}

func TestDiscoverRunMatchFailuresWriteNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		gitlab, env, want string
	}{
		"not an administrator": {"", "GITLAB_TOKEN=glpat-test\n", "administrator"},
		"no token":             {"gitlab:\n  base_url: http://127.0.0.1:1\n  project: g/p\n", "", "token"},
	} {
		t.Run(name, func(t *testing.T) {
			gitlab := tc.gitlab
			if gitlab == "" {
				gl := fakeGitLabAdmin(t, false)
				gitlab = "gitlab:\n  base_url: " + gl.URL + "\n  project: g/p\n"
			}
			srv, dir := newDiscoverProject(t, gitlab, tc.env)
			req := httptest.NewRequest("POST", "/api/discover/run?project=demo&matchGitlab=true", nil)
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("the reason must say %q, got %q", tc.want, rec.Body.String())
			}
			if _, err := os.Stat(filepath.Join(dir, "mappings", "users.yaml")); err == nil {
				t.Error("a failed match must not leave a users.yaml behind")
			}
		})
	}
}
