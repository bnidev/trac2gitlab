package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/state"
)

// overviewScript prints what the home page shows for each case on stdin: the
// project from /api/projects and the answer of /api/status.
const overviewScript = `
const fs = require("fs"), vm = require("vm");
const page = {addEventListener() {}};
const ctx = vm.createContext({document: page, window: page, location: {href: "", hash: ""}});
vm.runInContext(fs.readFileSync("web/static/app.js", "utf8"), ctx);
ctx.cases = JSON.parse(fs.readFileSync(0, "utf8"));
vm.runInContext(` + "`" + `(async () => {
  const out = [];
  for (const c of cases) {
    const answers = {
      "/api/project/connection": {tracBaseUrl: "http://trac", gitlabUrl: "http://gitlab", gitlabProject: "g/b", tracOk: true, gitlabOk: true},
      "/api/preflight": {exists: true, verdict: "READY"},
      "/api/users": {exists: true, users: [{resolved: true}]},
      "/api/status": c.status,
      "/api/job": {exists: false},
    };
    getJSON = async url => answers[url.split("?")[0]];
    app.projects = [c.project];
    const o = await projectOverview(c.project);
    out.push({home: o.status, step: STEPS[o.step].id, validated: o.validated});
  }
  return JSON.stringify(out);
})()` + "`" + `, ctx).then(console.log);
`

// TestValidationCountsForItsTarget: a validation, passed or failed, counts only
// for the GitLab project it checked, on every place the wizard shows it (#154).
func TestValidationCountsForItsTarget(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	clearGitLabEnv(t)

	exported := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	validated := exported.Add(2 * time.Hour)
	a := &state.Target{Key: "1@t1", URL: "http://127.0.0.1:1", ID: 1, Path: "g/a"}
	b := &state.Target{Key: "2@t2", URL: "http://127.0.0.1:1", ID: 2, Path: "g/b"}
	run := func(target *state.Target, finished time.Time) *state.Migration {
		return &state.Migration{Status: state.StatusCompleted, FinishedAt: &finished, Target: target, ExportStartedAt: &exported,
			Phases: map[string]*state.Phase{"issues": {Status: state.StatusCompleted}}}
	}
	before, after := validated.Add(-time.Hour), validated.Add(time.Hour)
	interrupted := run(b, before)
	interrupted.Status = state.StatusRunning
	const failedExport = "ticket #2: boom"

	type view struct {
		Home      string
		Step      string
		Validated bool
	}
	tests := []struct {
		name, verdict string
		checked       *state.Target // nil: a report from an older version
		run           *state.Migration
		exportError   string
		want          view
	}{
		{"validated here", "PASS WITH WARNINGS", b, run(b, before), "", view{"Validated with warnings", "finish", true}},
		{"failed here", "FAIL", b, run(b, before), "", view{"Validation failed", "finish", false}},
		{"validated elsewhere", "PASS WITH WARNINGS", a, run(b, after), "", view{"READY", "finish", false}},
		{"failed elsewhere", "FAIL", a, run(b, after), "", view{"READY", "finish", false}},
		{"failed elsewhere, not executed here", "FAIL", a, run(a, before), "", view{"READY", "dryrun", false}},
		{"validated elsewhere, no recorded run", "PASS", a, nil, "", view{"READY", "dryrun", false}},
		{"failed elsewhere, no recorded run", "FAIL", a, nil, "", view{"READY", "dryrun", false}},
		{"executed again since", "PASS", b, run(b, after), "", view{"READY", "finish", false}},
		{"execute interrupted since", "PASS", b, interrupted, "", view{"Execute: interrupted", "execute", false}},
		{"old report", "PASS", nil, run(b, before), "", view{"Validated", "finish", true}},
		{"old report, executed here since", "PASS", nil, run(b, after), "", view{"READY", "finish", false}},
		{"old failed report from elsewhere", "FAIL", nil, run(a, before), "", view{"READY", "dryrun", false}},
		{"incomplete export", "PASS", b, run(b, before), failedExport, view{"Export incomplete", "export", false}},
		{"failed for an incomplete export", "FAIL", b, run(b, before), failedExport, view{"Validation failed", "export", false}},
	}

	var cases []map[string]any
	for _, tc := range tests {
		root := t.TempDir()
		dir := filepath.Join(root, "demo")
		for path, content := range map[string]string{
			"migration.yaml":        "gitlab:\n  base_url: http://127.0.0.1:1\n  project: g/b\n",
			"data/tickets/1.json":   "{}",
			"reports/preflight.md":  "STATUS: READY\n",
			"reports/validation.md": "STATUS: " + tc.verdict + "\n",
		} {
			path = filepath.Join(dir, path)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(filepath.Join(dir, "reports", "validation.md"), validated, validated); err != nil {
			t.Fatal(err)
		}
		export := state.Export{Status: state.StatusCompleted, StartedAt: exported}
		if tc.exportError != "" {
			export.Status, export.Error = state.StatusFailed, tc.exportError
		}
		if err := state.SaveExport(dir, export); err != nil {
			t.Fatal(err)
		}
		if tc.checked != nil {
			if err := state.SaveValidation(dir, state.Validation{Target: tc.checked, StartedAt: validated}); err != nil {
				t.Fatal(err)
			}
		}
		if tc.run != nil {
			if err := tc.run.Save(filepath.Join(dir, "state", "migration.yaml")); err != nil {
				t.Fatal(err)
			}
		}
		srv, err := New(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newRequest("GET", "/api/status?project=demo", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", tc.name, rec.Code, rec.Body.String())
		}
		cases = append(cases, map[string]any{"project": ListProjects(root)[0], "status": json.RawMessage(rec.Body.Bytes())})
	}

	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", overviewScript)
	cmd.Stdin = strings.NewReader(string(input))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var got []view
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(tests) {
		t.Fatalf("unexpected output %q (%v)", out, err)
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got[i] != tc.want {
				t.Errorf("shows %+v, want %+v", got[i], tc.want)
			}
		})
	}
}
