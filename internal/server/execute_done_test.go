package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
)

// TestStatusMatchesTargetAndExport: the last execute counts only for the GitLab
// target it wrote to and the export it ran with (#130).
func TestStatusMatchesTargetAndExport(t *testing.T) {
	exported := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	finished := exported.Add(time.Hour)
	target := &state.Target{Key: "1@t1", URL: "http://127.0.0.1:1", ID: 1, Path: "group/a"}
	run := func(target *state.Target, export *time.Time) *state.Migration {
		return &state.Migration{Status: state.StatusCompleted, FinishedAt: &finished, Target: target, ExportStartedAt: export,
			Phases: map[string]*state.Phase{"issues": {Status: state.StatusCompleted}}}
	}
	for _, tc := range []struct {
		name         string
		run          *state.Migration
		project      string
		preflightKey string // from a preflight for the current settings
		export       time.Time
		sameTarget   bool
		sameExport   bool
	}{
		{"no run", &state.Migration{Status: state.StatusPending}, "group/b", "", exported, true, true},
		{"same", run(target, &exported), "group/a", "", exported, true, true},
		{"other target", run(target, &exported), "group/b", "", exported, false, true},
		{"new export", run(target, &exported), "group/a", "", finished.Add(time.Hour), true, false},
		{"renamed", run(target, &exported), "group/new", "1@t1", exported, true, true},
		{"recreated", run(target, &exported), "group/a", "2@t2", exported, false, true},
		{"newer dry-run", state.Begin(run(target, &exported), true), "group/b", "", exported, false, true},
		{"old state file", run(nil, nil), "group/b", "2@t2", exported, true, true},
		{"old state file, new export", run(nil, nil), "group/a", "", finished.Add(time.Hour), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			if err := os.MkdirAll(filepath.Join(dir, "reports"), 0755); err != nil {
				t.Fatal(err)
			}
			yaml := "gitlab:\n  base_url: http://127.0.0.1:1\n  project: " + tc.project + "\n"
			if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if err := tc.run.Save(filepath.Join(dir, "state", "migration.yaml")); err != nil {
				t.Fatal(err)
			}
			if err := state.SaveExport(dir, state.Export{Status: state.StatusCompleted, StartedAt: tc.export}); err != nil {
				t.Fatal(err)
			}
			if tc.preflightKey != "" {
				cfg, err := config.LoadProject(dir)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(PreflightResult{Verdict: "READY", Settings: preflightSettings(&cfg), Target: tc.preflightKey})
				if err := os.WriteFile(filepath.Join(dir, "reports", "preflight.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newRequest("GET", "/api/status?project=demo", nil))
			var got struct {
				Status                 string
				SameTarget, SameExport bool
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.run.Status || got.SameTarget != tc.sameTarget || got.SameExport != tc.sameExport {
				t.Fatalf("got %+v, want target %v, export %v", got, tc.sameTarget, tc.sameExport)
			}
		})
	}
}

// A finished execute or validate job belongs to the target it ran against, so saving
// another target drops it, and saving anything else keeps it.
func TestSavingAnotherTargetForgetsJob(t *testing.T) {
	for _, tc := range []struct {
		name, kind, put string
		kept            bool
	}{
		{"other project", "execute", `{"gitlabProject":"group/b"}`, false},
		{"other project, validate", "validate", `{"gitlabProject":"group/b"}`, false},
		{"other project, export", "export", `{"gitlabProject":"group/b"}`, true},
		{"same project", "execute", `{"gitlabProject":"group/a"}`, true},
		{"only Trac", "execute", `{"tracBaseUrl":"http://127.0.0.1:2"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte("gitlab:\n  project: group/a\n"), 0600); err != nil {
				t.Fatal(err)
			}
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := srv.Jobs.Start(dir, tc.kind, func(*Job) error { return nil }); err != nil {
				t.Fatal(err)
			}
			for srv.Jobs.Latest(dir).Status == "running" {
				time.Sleep(time.Millisecond)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newRequest("PUT", "/api/project/connection?project=demo", strings.NewReader(tc.put)))
			if rec.Code != http.StatusOK {
				t.Fatalf("save status %d: %s", rec.Code, rec.Body.String())
			}
			if kept := srv.Jobs.Latest(dir) != nil; kept != tc.kept {
				t.Fatalf("job kept = %v, want %v", kept, tc.kept)
			}
		})
	}
}
