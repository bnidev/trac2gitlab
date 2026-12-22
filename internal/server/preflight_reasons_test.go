package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/preflight"
)

const mappedBob = "users:\n  bob:\n    trac_username: bob\n    gitlab: bob\n"

// preflightChecks runs preflight on fake services and returns the rows, which
// must be the same after the run and when the page loads the report.
func preflightChecks(t *testing.T, answers map[string]string, users string) (map[string]Check, PreflightResult) {
	t.Helper()
	t.Setenv("GITLAB_TOKEN", "x")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			body = map[string]string{
				"/xmlrpc": `<?xml version="1.0"?><methodResponse><params><param><value><array><data><value><string>ticket.get</string></value>` +
					`<value><string>ticket.query</string></value><value><string>wiki.getPage</string></value></data></array></value></param></params></methodResponse>`,
				"/api/v4/projects/g/p":           `{"id":1,"path_with_namespace":"g/p"}`,
				"/api/v4/projects/1":             `{"id":1,"path_with_namespace":"g/p"}`,
				"/api/v4/user":                   `{"id":9,"is_admin":true}`,
				"/api/v4/projects/1/members/all": `[{"id":9,"username":"bob","access_level":50}]`,
			}[r.URL.Path]
		}
		w.Header().Set("Content-Type", "application/json")
		switch body {
		case "":
			_, _ = w.Write([]byte("[]"))
		case "401", "403", "404":
			var code int
			_, _ = fmt.Sscan(body, &code)
			w.WriteHeader(code)
			_, _ = fmt.Fprintf(w, `{"message":"%d"}`, code)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(ts.Close)

	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	for _, name := range []string{"mappings", "data/tickets"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	conf := "trac:\n  base_url: " + ts.URL + "\n  rpc_path: /xmlrpc\ngitlab:\n  base_url: " + ts.URL + "\n  api_path: /api/v4\n  project: g/p\n"
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	if users != "" {
		if err := os.WriteFile(filepath.Join(dir, "mappings", "users.yaml"), []byte(users), 0644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(method, path string) (result PreflightResult) {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newRequest(method, path+"?project=demo", nil))
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return result
	}
	run, load := get("POST", "/api/preflight/run"), get("GET", "/api/preflight")
	if run.Verdict != load.Verdict || !reflect.DeepEqual(run.Checks, load.Checks) {
		t.Errorf("after the run: %+v\non page load: %+v", run, load)
	}
	rows := map[string]Check{}
	for _, check := range run.Checks {
		if strings.Contains(check.Detail, root) {
			t.Errorf("row has an absolute path: %+v", check)
		}
		rows[check.Name] = check
	}
	return rows, run
}

func TestPreflightErrorsFailTheirRow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers map[string]string
		users   string
		row     string
		want    string
		verdict string
	}{
		{"mapping missing", nil, "", "Identities", "mappings/users.yaml is missing. Run Discover authors in the Identities step", "NOT READY"},
		{"mapping broken", nil, "users: [", "Identities", "mappings/users.yaml: parse user mapping: yaml", "NOT READY"},
		{"mapping incomplete", nil, "users:\n  bob:\n    trac_username: bob\n", "Identities", `user "bob" has no gitlab username`, "NOT READY"},
		{"wrong token", map[string]string{"/api/v4/projects/g/p": "401"}, mappedBob, "GitLab project", "401", "NOT READY"},
		{"project missing", map[string]string{"/api/v4/projects/g/p": "404"}, mappedBob, "GitLab project", "404", "NOT READY"},
		{"Trac without XML-RPC", map[string]string{"/xmlrpc": "404"}, mappedBob, "Trac XML-RPC", "no XML-RPC endpoint", "NOT READY"},
		{"issues not readable", map[string]string{"/api/v4/projects/1/issues": "403"}, mappedBob, "Target state", "list issues: ", "NOT READY"},
		{"user not readable", map[string]string{"/api/v4/user": "403"}, mappedBob, "Historical timestamps", "failed to get current user", "NOT READY"},
		{"members not readable", map[string]string{"/api/v4/user": `{"id":9}`, "/api/v4/projects/1/members/all": "403"}, mappedBob, "Historical timestamps", "failed to get members", "NOT READY"},
		{"role below Owner", map[string]string{"/api/v4/user": `{"id":9}`, "/api/v4/projects/1/members/all": `[{"id":9,"username":"bob","access_level":40}]`}, mappedBob, "Historical timestamps", "Maintainer", "BLOCKED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, result := preflightChecks(t, tc.answers, tc.users)
			if got := rows[tc.row]; got.State != "fail" || !strings.Contains(got.Detail, tc.want) {
				t.Errorf("row %+v, want fail and %q", got, tc.want)
			}
			if result.Verdict != tc.verdict {
				t.Errorf("verdict %s, want %s", result.Verdict, tc.verdict)
			}
			if tc.row == "GitLab project" && rows["Target state"].State == "pass" {
				t.Errorf("target state passes without a look at the target: %+v", rows["Target state"])
			}
		})
	}
	t.Run("all fine", func(t *testing.T) {
		rows, result := preflightChecks(t, nil, mappedBob)
		for _, check := range rows {
			if check.State == "fail" {
				t.Errorf("%+v", check)
			}
		}
		if !strings.HasPrefix(result.Verdict, "READY") {
			t.Errorf("verdict %s, errors %q", result.Verdict, result.Errors)
		}
	})
}

// A failure for a row that the table does not have gets its own row, and two
// failures of one row are both shown.
func TestEveryFailureHasARow(t *testing.T) {
	checks := toResult(&preflight.Report{Failures: []preflight.Notice{
		{Name: "Something new", Detail: "is broken"},
		{Name: preflight.CheckIdentities, Detail: "one"},
		{Name: preflight.CheckIdentities, Detail: "two"},
	}}).Checks
	want := map[string]string{"Something new": "is broken", "Identities": "one; two"}
	for _, check := range checks {
		if detail, ok := want[check.Name]; ok {
			if check.State != "fail" || check.Detail != detail {
				t.Errorf("%+v, want fail with %q", check, detail)
			}
			delete(want, check.Name)
		}
	}
	if len(want) > 0 {
		t.Errorf("no row for %v", want)
	}
}

// Reports of older versions kept the reason only in the errors.
func TestOlderPreflightReportShowsTheReasons(t *testing.T) {
	for _, tc := range []struct{ name, err, row, want string }{
		{"mapping missing", `identity mapping: read user mapping "DIR/mappings/users.yaml": open DIR/mappings/users.yaml: no such file or directory`,
			"Identities", "mappings/users.yaml is missing. Run Discover authors in the Identities step, then run preflight again"},
		{"mapping broken", "identity mapping: parse user mapping: yaml: line 1", "Identities", "cannot use mappings/users.yaml: parse user mapping: yaml: line 1"},
		{"mapping not readable", `identity mapping: read user mapping "DIR/mappings/users.yaml": open DIR/mappings/users.yaml: permission denied`,
			"Identities", `cannot use mappings/users.yaml: read user mapping "mappings/users.yaml": open mappings/users.yaml: permission denied`},
		{"Trac", "Trac XML-RPC: refused", "Trac XML-RPC", "refused"},
		{"GitLab", "GitLab project: 401", "GitLab project", "401"},
		{"issues", "list target issues: 403", "Target state", "403"},
		{"user", "get current GitLab user: 403", "Historical timestamps", "403"},
		{"role", "current role Guest cannot set historical timestamps", "Historical timestamps", "current role Guest cannot set historical timestamps"},
		{"conflict", "the target has other content: issue #1", "Target state", "the target has other content: issue #1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			if err := os.MkdirAll(filepath.Join(dir, "reports"), 0755); err != nil {
				t.Fatal(err)
			}
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write("migration.yaml", "gitlab:\n  project: g/p\n")
			cfg, err := config.LoadProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			old := map[string]any{
				"verdict": "NOT READY", "settings": preflightSettings(&cfg), "errors": []string{strings.ReplaceAll(tc.err, "DIR", dir)},
				"checks": []Check{{"Trac XML-RPC", "", "pass"}, {"GitLab project", "", "pass"}, {"Historical timestamps", "", "pass"},
					{"Target state", "0 existing issues", "pass"}, {"Identities", "0 unresolved in users.yaml", "pass"}},
			}
			raw, _ := json.Marshal(old)
			write("reports/preflight.json", string(raw))
			write("reports/preflight.md", "STATUS: NOT READY\n")
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newRequest("GET", "/api/preflight?project=demo", nil))
			var got PreflightResult
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Checks) != 5 {
				t.Fatalf("checks %+v", got.Checks)
			}
			for _, check := range got.Checks {
				if check.Name == tc.row && (check.State != "fail" || check.Detail != tc.want) {
					t.Errorf("%+v, want fail with %q", check, tc.want)
				}
			}
		})
	}
}
