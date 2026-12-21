package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// discoverStyle is what `discover` writes: every entry unresolved.
const discoverStyle = `# kept across saves
users:
    a@x.test:
        trac_email: a@x.test
        action: unresolved
        confidence: manual
    b@x.test:
        trac_email: b@x.test
        gitlab: carol
        confidence: manual
    c@x.test:
        trac_email: c@x.test
        action: unresolved
        confidence: manual
`

func newUsersProject(t *testing.T, cfg, usersYAML string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(dir, "mappings"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte("general:\n  log_level: info\n"+cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if usersYAML != "" {
		if err := os.WriteFile(filepath.Join(dir, "mappings", "users.yaml"), []byte(usersYAML), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return srv, dir
}

func rowsByKey(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	rows := map[string]map[string]any{}
	for _, u := range body["users"].([]any) {
		row := u.(map[string]any)
		rows[row["key"].(string)] = row
	}
	return rows
}

func TestPutUsersSetsAndClearsGitLabNames(t *testing.T) {
	srv, dir := newUsersProject(t, "", discoverStyle)

	code, _ := serve(t, srv, "PUT", "/api/users?project=demo",
		`{"users":{"a@x.test":"alice","b@x.test":"","c@x.test":"@bob"}}`)
	if code != http.StatusOK {
		t.Fatalf("PUT status %d", code)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "mappings", "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "# kept across saves") {
		t.Errorf("header comment lost:\n%s", text)
	}
	if strings.Count(text, "action: unresolved") != 1 {
		t.Errorf("only the cleared entry may stay unresolved:\n%s", text)
	}
	if !strings.Contains(text, "trac_email: a@x.test") {
		t.Errorf("other keys must be kept:\n%s", text)
	}

	_, body := serve(t, srv, "GET", "/api/users?project=demo", "")
	rows := rowsByKey(t, body)
	if got := rows["a@x.test"]; got["gitlab"] != "alice" || got["resolved"] != true {
		t.Errorf("a@x.test = %v, want alice and resolved", got)
	}
	if got := rows["c@x.test"]; got["gitlab"] != "bob" || got["resolved"] != true {
		t.Errorf("c@x.test = %v, want bob (leading @ stripped) and resolved", got)
	}
	if got := rows["b@x.test"]; got["resolved"] != false || got["action"] != "unresolved" {
		t.Errorf("b@x.test = %v, want explicitly unresolved after clearing", got)
	}
}

func TestPutUsersRejectsBadInput(t *testing.T) {
	srv, dir := newUsersProject(t, "", discoverStyle)
	before, _ := os.ReadFile(filepath.Join(dir, "mappings", "users.yaml"))

	for name, body := range map[string]string{
		"unknown key":  `{"users":{"nobody@x.test":"alice"}}`,
		"space":        `{"users":{"a@x.test":"al ice"}}`,
		"slash":        `{"users":{"a@x.test":"a/b"}}`,
		"not json":     `nope`,
		"valid + bad":  `{"users":{"a@x.test":"alice","c@x.test":"no good"}}`,
		"leading dash": `{"users":{"a@x.test":"-alice"}}`,
	} {
		if code, _ := serve(t, srv, "PUT", "/api/users?project=demo", body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	after, _ := os.ReadFile(filepath.Join(dir, "mappings", "users.yaml"))
	if string(before) != string(after) {
		t.Errorf("a rejected save must not change users.yaml:\n%s", after)
	}
}

func TestPutUsersWithoutMapping(t *testing.T) {
	srv, _ := newUsersProject(t, "", "")
	if code, _ := serve(t, srv, "PUT", "/api/users?project=demo", `{"users":{"a":"b"}}`); code != http.StatusNotFound {
		t.Fatalf("no users.yaml must be a 404, got %d", code)
	}
}

// fakeGitLab answers just what the user check needs: the project lookup, the
// project members, and the instance-wide username search.
func fakeGitLab(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v4/projects/g/p":
			_, _ = w.Write([]byte(`{"id":5,"path_with_namespace":"g/p"}`))
		case r.URL.Path == "/api/v4/projects/5/members/all":
			_, _ = w.Write([]byte(`[{"id":11,"username":"alice"}]`))
		case r.URL.Path == "/api/v4/users" && r.URL.Query().Get("username") == "bob":
			_, _ = w.Write([]byte(`[{"id":12,"username":"bob"}]`))
		case r.URL.Path == "/api/v4/users":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestValidateUsersChecksGitLab(t *testing.T) {
	gl := fakeGitLab(t)
	users := `users:
    a@x.test:
        trac_email: a@x.test
        gitlab: alice
    b@x.test:
        trac_email: b@x.test
        gitlab: bob
    c@x.test:
        trac_email: c@x.test
        gitlab: ghost
    d@x.test:
        trac_email: d@x.test
        action: unresolved
`
	srv, dir := newUsersProject(t, "gitlab:\n  base_url: "+gl.URL+"\n  project: g/p\n", users)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("GITLAB_TOKEN=glpat-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, body := serve(t, srv, "POST", "/api/users/validate?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body["gitlabChecked"] != true {
		t.Fatalf("a configured GitLab must be checked, got %v", body)
	}
	rows := rowsByKey(t, body)
	check := func(key string) map[string]any {
		c, _ := rows[key]["check"].(map[string]any)
		return c
	}
	if c := check("a@x.test"); c["status"] != "found" || c["id"] != float64(11) {
		t.Errorf("project member alice = %v, want found id 11", c)
	}
	if c := check("b@x.test"); c["status"] != "found" || c["id"] != float64(12) {
		t.Errorf("non-member bob must be found by username search, got %v", c)
	}
	if c := check("c@x.test"); c["status"] != "missing" || c["error"] == "" {
		t.Errorf("ghost = %v, want missing with a reason", c)
	}
	if rows["d@x.test"]["check"] != nil {
		t.Errorf("an unresolved entry has nothing to check, got %v", rows["d@x.test"]["check"])
	}
	if body["ok"] != false {
		t.Errorf("ok must be false while a user is missing or unresolved, got %v", body["ok"])
	}
	missing := body["missing"].([]any)
	if len(missing) != 1 || missing[0] != "c@x.test" {
		t.Errorf("missing = %v, want [c@x.test]", missing)
	}
}

func TestValidateUsersAllGoodIsOK(t *testing.T) {
	gl := fakeGitLab(t)
	users := "users:\n    a@x.test:\n        trac_email: a@x.test\n        gitlab: alice\n"
	srv, dir := newUsersProject(t, "gitlab:\n  base_url: "+gl.URL+"\n  project: g/p\n", users)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("GITLAB_TOKEN=glpat-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, body := serve(t, srv, "POST", "/api/users/validate?project=demo", "")
	if body["ok"] != true || body["gitlabChecked"] != true {
		t.Fatalf("every user found must be ok and checked, got %v", body)
	}
}

func TestValidateUsersWithoutTokenStaysLocal(t *testing.T) {
	// base_url points at a closed port: any network attempt would fail loudly.
	users := "users:\n    a@x.test:\n        trac_email: a@x.test\n        gitlab: alice\n"
	srv, _ := newUsersProject(t, "gitlab:\n  base_url: http://127.0.0.1:1\n  project: g/p\n", users)
	_, body := serve(t, srv, "POST", "/api/users/validate?project=demo", "")
	if body["gitlabChecked"] != false {
		t.Fatalf("no token means no GitLab check, got %v", body)
	}
	if reason, _ := body["gitlabNote"].(string); reason == "" {
		t.Errorf("the response must say why GitLab was not checked, got %v", body)
	}
	if body["ok"] != true {
		t.Errorf("local-only validation of a filled mapping is still ok, got %v", body["ok"])
	}
}

func TestValidateUsersReportsUnreachableGitLab(t *testing.T) {
	users := "users:\n    a@x.test:\n        trac_email: a@x.test\n        gitlab: alice\n"
	srv, dir := newUsersProject(t, "gitlab:\n  base_url: http://127.0.0.1:1\n  project: g/p\n", users)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("GITLAB_TOKEN=glpat-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, body := serve(t, srv, "POST", "/api/users/validate?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("an unreachable GitLab is a result, not a server error: %d", code)
	}
	if body["gitlabChecked"] != false || body["gitlabNote"] == "" {
		t.Fatalf("expected an unchecked result with a reason, got %v", body)
	}
	if body["ok"] == true {
		t.Errorf("a mapping that could not be verified must not report ok")
	}
}

func TestPutUsersDemotesEmailConfidenceOnlyWhenEdited(t *testing.T) {
	users := `users:
    a@x.test:
        trac_email: a@x.test
        gitlab: alice
        confidence: email
    b@x.test:
        trac_email: b@x.test
        gitlab: bob
        confidence: email
`
	srv, _ := newUsersProject(t, "", users)
	_, before := serve(t, srv, "GET", "/api/users?project=demo", "")
	if rowsByKey(t, before)["a@x.test"]["confidence"] != "email" {
		t.Fatalf("the table must expose confidence, got %v", rowsByKey(t, before)["a@x.test"])
	}

	// a is changed by hand, b is saved with the value it already had.
	if code, _ := serve(t, srv, "PUT", "/api/users?project=demo", `{"users":{"a@x.test":"alicia","b@x.test":"Bob"}}`); code != http.StatusOK {
		t.Fatalf("PUT status %d", code)
	}
	_, after := serve(t, srv, "GET", "/api/users?project=demo", "")
	rows := rowsByKey(t, after)
	if rows["a@x.test"]["confidence"] != "manual" || rows["a@x.test"]["gitlab"] != "alicia" {
		t.Errorf("an edited entry is no longer an email match: %v", rows["a@x.test"])
	}
	if rows["b@x.test"]["confidence"] != "email" {
		t.Errorf("an unchanged entry keeps its email provenance: %v", rows["b@x.test"])
	}
}

func TestValidateUsersFailedLookupIsNotMissing(t *testing.T) {
	gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/projects/g/p":
			_, _ = w.Write([]byte(`{"id":5,"path_with_namespace":"g/p"}`))
		case "/api/v4/projects/5/members/all":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, `{"message":"403 Forbidden"}`, http.StatusForbidden)
		}
	}))
	t.Cleanup(gl.Close)
	users := "users:\n    a@x.test:\n        trac_email: a@x.test\n        gitlab: alice\n"
	srv, dir := newUsersProject(t, "gitlab:\n  base_url: "+gl.URL+"\n  project: g/p\n", users)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("GITLAB_TOKEN=glpat-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, body := serve(t, srv, "POST", "/api/users/validate?project=demo", "")
	if body["gitlabChecked"] != false || body["gitlabNote"] == "" || body["ok"] == true {
		t.Fatalf("a failed lookup must be unchecked with a reason, got %v", body)
	}
	if missing := body["missing"].([]any); len(missing) != 0 {
		t.Errorf("a failed lookup must not report missing users, got %v", missing)
	}
}
