package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// holdingGitLab serves the projects g/p (ID 5) and g/q (ID 6), both empty. Runs
// stop at the version check until release is closed.
func holdingGitLab(t *testing.T) (url string, release func()) {
	t.Helper()
	hold := make(chan struct{})
	release = sync.OnceFunc(func() { close(hold) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `[]`
		switch r.URL.Path {
		case "/api/v4/projects/5", "/api/v4/projects/g/p":
			body = `{"id":5,"path_with_namespace":"g/p","created_at":"2024-01-01T00:00:00Z"}`
		case "/api/v4/projects/6", "/api/v4/projects/g/q":
			body = `{"id":6,"path_with_namespace":"g/q","created_at":"2024-01-02T00:00:00Z"}`
		case "/api/v4/version":
			<-hold
			body = `{"version":"19.5.5"}`
		case "/api/v4/user":
			body = `{"id":1}`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(release)
	return srv.URL, release
}

// addReadyProject creates a wizard project whose preflight passed just now.
func addReadyProject(t *testing.T, root, name, gitlabYAML string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0755); err != nil {
		t.Fatal(err)
	}
	yaml := "trac:\n  base_url: http://127.0.0.1:1\ngitlab:\n  token: x\n" + gitlabYAML + "import_options:\n  import_issues: false\n  import_milestones: false\n  import_notes: false\n  import_attachments: false\n"
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	passPreflight(t, dir)
}

func passPreflight(t *testing.T, dir string) {
	t.Helper()
	cfg, err := config.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(PreflightResult{Verdict: "READY", Settings: preflightSettings(&cfg), StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "reports"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reports", "preflight.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
}

func postRun(srv *Server, path, project string) (int, string) {
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newRequest("POST", path+"?project="+project, strings.NewReader(`{"confirm":true}`)))
	return rec.Code, rec.Body.String()
}

func waitForJob(t *testing.T, srv *Server, dir string) *Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if j := srv.Jobs.Latest(dir); j != nil && j.Status != "running" {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("job in %s did not end", dir)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func clearGitLabEnv(t *testing.T) {
	for _, name := range []string{"GITLAB_URL", "GITLAB_HOST", "GITLAB_PROJECT", "GITLAB_PROJECT_ID", "GITLAB_TOKEN"} {
		t.Setenv(name, "")
	}
}

// TestExecuteRefusesBusyTarget: a second project must not write to a GitLab
// project that another one is writing to, however the target is written (#136).
func TestExecuteRefusesBusyTarget(t *testing.T) {
	clearGitLabEnv(t)
	for _, tc := range []struct {
		name, url, project, path string
		want                     int
	}{
		{"same settings", "http://127.0.0.1:%s", "project: g/p", "/api/migrate/execute", http.StatusConflict},
		{"trailing slash", "http://127.0.0.1:%s/", "project: g/p", "/api/migrate/execute", http.StatusConflict},
		{"numeric ID", "http://127.0.0.1:%s", "project: \"\"\n  project_id: 5", "/api/migrate/execute", http.StatusConflict},
		{"other host name and case", "http://LocalHost:%s", "project: g/p", "/api/migrate/execute", http.StatusConflict},
		{"other GitLab project", "http://127.0.0.1:%s", "project: g/q", "/api/migrate/execute", http.StatusOK},
		{"dry-run", "http://127.0.0.1:%s", "project: g/p", "/api/migrate/dry-run", http.StatusOK},
		{"export", "http://127.0.0.1:%s", "project: g/p", "/api/export/run", http.StatusOK},
		{"validate", "http://127.0.0.1:%s", "project: g/p", "/api/validate/run", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url, release := holdingGitLab(t)
			port := url[strings.LastIndex(url, ":")+1:]
			root := t.TempDir()
			addReadyProject(t, root, "first", "  base_url: "+url+"\n  project: g/p\n")
			addReadyProject(t, root, "second", "  base_url: "+fmt.Sprintf(tc.url, port)+"\n  "+tc.project+"\n")
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if code, body := postRun(srv, "/api/migrate/execute", "first"); code != http.StatusOK {
				t.Fatalf("first execute: %d %s", code, body)
			}
			code, body := postRun(srv, tc.path, "second")
			if code != tc.want {
				t.Fatalf("second run: %d %s, want %d", code, body, tc.want)
			}
			if code == http.StatusConflict && !strings.Contains(body, `"first"`) {
				t.Fatalf("error does not name the other project: %s", body)
			}
			release()
			waitForJob(t, srv, filepath.Join(root, "first"))
			if code == http.StatusOK {
				waitForJob(t, srv, filepath.Join(root, "second"))
			}
		})
	}
}

// TestExecuteTargetIsClaimedOnce starts many projects at the same moment.
func TestExecuteTargetIsClaimedOnce(t *testing.T) {
	clearGitLabEnv(t)
	url, release := holdingGitLab(t)
	root := t.TempDir()
	const n = 12
	for i := range n {
		addReadyProject(t, root, fmt.Sprintf("p%d", i), "  base_url: "+url+"\n  project: g/p\n")
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = postRun(srv, "/api/migrate/execute", fmt.Sprintf("p%d", i))
		}()
	}
	wg.Wait()
	release()
	started := 0
	for i, code := range codes {
		if code == http.StatusOK {
			started++
			waitForJob(t, srv, filepath.Join(root, fmt.Sprintf("p%d", i)))
		} else if code != http.StatusConflict {
			t.Errorf("p%d: status %d", i, code)
		}
	}
	if started != 1 {
		t.Fatalf("%d executes started, want 1", started)
	}
}

// TestExecuteNeedsPreflightAfterOtherProject: a verdict from before another
// project wrote to the target says nothing about what is in it now.
func TestExecuteNeedsPreflightAfterOtherProject(t *testing.T) {
	clearGitLabEnv(t)
	url, release := holdingGitLab(t)
	release()
	root := t.TempDir()
	for _, name := range []string{"first", "second"} {
		addReadyProject(t, root, name, "  base_url: "+url+"\n  project: g/p\n")
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	execute := func(name string, want int) {
		t.Helper()
		code, body := postRun(srv, "/api/migrate/execute", name)
		if code != want {
			t.Fatalf("execute %s: %d %s, want %d", name, code, body, want)
		}
		if code == http.StatusConflict && !strings.Contains(body, "run preflight again") {
			t.Fatalf("execute %s: %s", name, body)
		}
		if code == http.StatusOK {
			waitForJob(t, srv, filepath.Join(root, name))
		}
	}
	execute("first", http.StatusOK)
	execute("first", http.StatusOK) // its own rerun needs no new preflight
	execute("second", http.StatusConflict)
	passPreflight(t, filepath.Join(root, "second"))
	execute("second", http.StatusOK)
	execute("first", http.StatusConflict)
}

// TestExecuteUnknownTarget: without the project's identity there is no way to
// tell who else writes to it, so nothing starts.
func TestExecuteUnknownTarget(t *testing.T) {
	clearGitLabEnv(t)
	url, _ := holdingGitLab(t)
	root := t.TempDir()
	addReadyProject(t, root, "demo", "  base_url: "+url+"\n  project: g/missing\n")
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := postRun(srv, "/api/migrate/execute", "demo"); code != http.StatusBadGateway || srv.Jobs.Latest(filepath.Join(root, "demo")) != nil {
		t.Fatalf("status %d: %s", code, body)
	}
}
