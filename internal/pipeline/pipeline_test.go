package pipeline

import (
	"errors"
	"io"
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

// TestMigrateKeepsFailure: a phase that stops must leave the saved run failed,
// also when a later phase works.
func TestMigrateKeepsFailure(t *testing.T) {
	cfg := fakeProject(t)
	cfg.ImportOptions.UsersFile = filepath.Join(cfg.ProjectDir, "missing.yaml") // stops the notes phase
	cfg.ImportOptions.ImportNotes, cfg.ImportOptions.ImportWiki = true, true

	if _, err := Migrate(cfg, nil); !errors.Is(err, ErrPhaseFailures) {
		t.Fatalf("err = %v, want ErrPhaseFailures", err)
	}
	run, err := state.Load(filepath.Join(cfg.ProjectDir, "state", "migration.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	notes, wiki := run.Phases["notes"], run.Phases["wiki"]
	if run.Status != state.StatusFailed || notes.Status != state.StatusFailed || len(notes.Errors) != 1 || wiki.Status != state.StatusCompleted {
		t.Fatalf("run=%s notes=%+v wiki=%+v", run.Status, notes, wiki)
	}
}

// TestDryRunAfterExecuteKeepsExecute: a newer dry-run must not erase the
// record of the last real run (#88).
func TestDryRunAfterExecuteKeepsExecute(t *testing.T) {
	cfg := fakeProject(t)
	cfg.ImportOptions.ImportWiki = true
	path := filepath.Join(cfg.ProjectDir, "state", "migration.yaml")

	cfg.DryRun = false
	if _, err := Migrate(cfg, nil); err != nil {
		t.Fatalf("execute: %v", err)
	}
	cfg.DryRun = true
	if _, err := Migrate(cfg, nil); err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	run, err := state.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	last := run.LastExecuteRun()
	if !run.DryRun || last == nil || last.DryRun || last.Status != state.StatusCompleted || last.Phases["wiki"] == nil {
		t.Fatalf("run=%+v last execute=%+v", run, last)
	}

	cfg.DryRun = false
	if _, err := Migrate(cfg, nil); err != nil {
		t.Fatalf("second execute: %v", err)
	}
	if run, err = state.Load(path); err != nil {
		t.Fatal(err)
	}
	if run.DryRun || run.LastExecute != nil || run.Status != state.StatusCompleted {
		t.Fatalf("after second execute: %+v", run)
	}
}

// TestExecuteRecordsTargetAndExport: a real run records where it wrote and
// which export it imported, a dry-run keeps that record, and a run into another
// target starts fresh instead of continuing the old target's phases (#130).
func TestExecuteRecordsTargetAndExport(t *testing.T) {
	cfg := fakeProject(t)
	cfg.ImportOptions.ImportWiki = true
	started := time.Now().UTC()
	if err := state.SaveExport(cfg.ProjectDir, state.Export{Status: state.StatusCompleted, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	migrate := func(projectID int, dryRun bool) *state.Migration {
		t.Helper()
		cfg.GitLab.ProjectID, cfg.GitLab.ProjectPath, cfg.DryRun = projectID, "", dryRun
		if _, err := Migrate(cfg, nil); err != nil {
			t.Fatal(err)
		}
		run, err := state.Load(filepath.Join(cfg.ProjectDir, "state", "migration.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	if err := os.MkdirAll(filepath.Join(cfg.ProjectDir, "data", "milestones"), 0755); err != nil {
		t.Fatal(err)
	}
	want := state.Target{Key: "1", URL: cfg.GitLab.BaseURL, ID: 1, Path: "g/p"}

	run := migrate(1, false)
	if run.Target == nil || *run.Target != want || run.ExportStartedAt == nil || !run.ExportStartedAt.Equal(started) {
		t.Fatalf("execute recorded target %+v, export %v", run.Target, run.ExportStartedAt)
	}
	run = migrate(2, true)
	if run.Target != nil || run.LastExecute == nil || run.LastExecute.Target == nil || *run.LastExecute.Target != want {
		t.Fatalf("after a dry-run on another target: %+v, last execute %+v", run, run.LastExecute)
	}
	cfg.ImportOptions.ImportWiki, cfg.ImportOptions.ImportMilestones = false, true
	run = migrate(2, false)
	if run.Target == nil || run.Target.Path != "g/q" || run.Phases["wiki"] != nil || run.Phases["milestones"] == nil {
		t.Fatalf("execute on another target continued the old record: %+v", run)
	}
}

// fakeProject returns a config for a project with an empty export, pointed at
// a fake GitLab that accepts every request and has no content.
func fakeProject(t *testing.T) *config.Config {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `[]`
		switch r.URL.Path {
		case "/api/v4/projects/1":
			body = `{"id":1,"path_with_namespace":"g/p"}`
		case "/api/v4/projects/2":
			body = `{"id":2,"path_with_namespace":"g/q"}`
		case "/api/v4/version", "/api/v4/user":
			body = `{"version":"19.5.5","id":1}`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "wiki"), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{ProjectDir: dir}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
	cfg.ExportOptions.ExportDir = filepath.Join(dir, "data")
	return cfg
}

// TestMigrateRefusesForeignMilestone: a milestone somebody else made stops the
// run before anything is written, in GitLab or in the project directory (#131).
func TestMigrateRefusesForeignMilestone(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes++
		}
		w.Header().Set("Content-Type", "application/json")
		body := `[]`
		switch r.URL.Path {
		case "/api/v4/projects/1":
			body = `{"id":1,"path_with_namespace":"g/p"}`
		case "/api/v4/version", "/api/v4/user":
			body = `{"version":"19.5.5","id":1}`
		case "/api/v4/projects/1/milestones":
			body = `[{"id":7,"title":"2.0","description":"pre-existing","state":"active"}]`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	cfg := fakeProject(t)
	cfg.GitLab.BaseURL = srv.URL
	cfg.ImportOptions.ImportMilestones = true
	dir := filepath.Join(cfg.ExportOptions.ExportDir, "milestones")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "milestone-2.0.json"), []byte(`{"name":"2.0","description":"from Trac"}`), 0644); err != nil {
		t.Fatal(err)
	}

	for _, dryRun := range []bool{true, false} {
		cfg.DryRun = dryRun
		if _, err := Migrate(cfg, nil); err == nil || !strings.Contains(err.Error(), `milestone "2.0"`) {
			t.Fatalf("dry-run=%v: err = %v, want it to name the milestone", dryRun, err)
		}
	}
	if writes != 0 {
		t.Fatalf("%d write requests, want none", writes)
	}
	for _, path := range []string{"state/migration.yaml", "data/trac-milestones.json"} {
		if _, err := os.Stat(filepath.Join(cfg.ProjectDir, path)); !os.IsNotExist(err) {
			t.Fatalf("%s was written: %v", path, err)
		}
	}
}
