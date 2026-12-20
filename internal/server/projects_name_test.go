package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectNameCases is the one table for the project name rule. The same
// cases drive creating, listing and opening, so all three stay in step.
var projectNameCases = []struct {
	name  string
	valid bool
}{
	{"demo", true},
	{"acme-platform", true},
	{"my_project", true},
	{"my.project", true},
	{"v1.2.3", true},
	{"a..b", true}, // one path element, not a parent reference
	{"A9", true},
	{"x", true},
	{strings.Repeat("a", 64), true},

	{"", false},
	{".", false},
	{"..", false},
	{"...", false},
	{".hidden", false},
	{"-flag", false},
	{"_x", false},
	{"a/b", false},
	{`a\b`, false},
	{"../evil", false},
	{"/etc", false},
	{"%2e%2e", false},
	{"a%2fb", false},
	{"my project", false},
	{"tab\there", false},
	{"nul\x00byte", false},
	{"projekt-ä", false},
	{"проект", false},
	{"a\u2215b", false}, // division slash, looks like a separator
	{strings.Repeat("a", 65), false},
}

func TestValidProjectName(t *testing.T) {
	for _, tc := range projectNameCases {
		if got := ValidProjectName(tc.name); got != tc.valid {
			t.Errorf("ValidProjectName(%q) = %v, want %v", tc.name, got, tc.valid)
		}
	}
}

func writeProjectConfig(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte("general:\n  log_level: info\n"), 0644); err != nil {
		t.Fatal(err)
	}
}

// Every listed project can be opened, and folders that break the rule are not
// listed: the wizard could not open them.
func TestListedProjectsCanBeOpened(t *testing.T) {
	root := t.TempDir()
	var made []string
	for _, tc := range projectNameCases {
		if tc.name == "" || strings.ContainsAny(tc.name, "/\\\x00") || tc.name == "." || tc.name == ".." {
			continue // not a single folder name on disk
		}
		writeProjectConfig(t, filepath.Join(root, tc.name))
		made = append(made, tc.name)
	}

	listed := map[string]bool{}
	for _, p := range ListProjects(root) {
		listed[p.Name] = true
		if got := ResolveProject(root, p.Name); got != p.Dir {
			t.Errorf("listed project %q opens %q, want %q", p.Name, got, p.Dir)
		}
	}
	for _, tc := range projectNameCases {
		if !containsString(made, tc.name) {
			continue
		}
		if listed[tc.name] != tc.valid {
			t.Errorf("project %q listed = %v, want %v", tc.name, listed[tc.name], tc.valid)
		}
	}
}

// A name that breaks the rule never becomes a path under root.
func TestResolveProjectRejectsInvalidNames(t *testing.T) {
	root := t.TempDir()
	writeProjectConfig(t, filepath.Join(root, "demo"))
	for _, tc := range projectNameCases {
		if tc.valid || tc.name == "" {
			continue
		}
		if got := ResolveProject(root, tc.name); got != root {
			t.Errorf("ResolveProject(%q) = %q, want root %q", tc.name, got, root)
		}
	}
}

// A query string decodes once: ?project=%2e%2e arrives as "..", which is refused.
func TestProjectQueryEncodedTraversal(t *testing.T) {
	root := t.TempDir()
	writeProjectConfig(t, filepath.Join(root, "demo"))
	for _, q := range []string{"%2e%2e", "%2E%2E%2Fetc", "..%2f..", "%252e%252e", "a%5cb"} {
		req := httptest.NewRequest("GET", "/api/status?project="+q, nil)
		if got := ResolveProject(root, req.URL.Query().Get("project")); got != root {
			t.Errorf("?project=%s opens %q, want root", q, got)
		}
	}
}

func TestCreateProjectNameRule(t *testing.T) {
	for _, tc := range projectNameCases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.NewReader(`{"name":` + jsonString(tc.name) + `}`)
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newRequest("POST", "/api/projects", body))
			if tc.valid {
				if rec.Code != http.StatusOK {
					t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body.String())
				}
				if _, err := os.Stat(filepath.Join(root, tc.name, "migration.yaml")); err != nil {
					t.Fatalf("project not created: %v", err)
				}
				if got := ResolveProject(root, tc.name); got != filepath.Join(root, tc.name) {
					t.Fatalf("created project opens %q", got)
				}
				return
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body.String())
			}
			entries, _ := os.ReadDir(root)
			if len(entries) != 0 {
				t.Fatalf("a refused name must create nothing, root holds %d entries", len(entries))
			}
			parent, _ := os.ReadDir(filepath.Dir(root))
			for _, e := range parent {
				if e.Name() == "migration.yaml" {
					t.Fatal("a refused name wrote outside root")
				}
			}
		})
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
