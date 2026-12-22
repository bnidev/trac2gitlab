package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "migration.yaml")
	m := New(true)
	m.StartPhase("issues")
	m.FinishPhase("issues", 11, 10, 1, 0, "", []string{"issue #4 failed"})
	m.Finish(true)
	if err := m.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !loaded.DryRun || loaded.Status != StatusFailed {
		t.Fatalf("loaded = %+v", loaded)
	}
	phase := loaded.Phases["issues"]
	if phase == nil || phase.Total != 11 || phase.Completed != 10 || phase.Failed != 1 || phase.Status != StatusFailed {
		t.Fatalf("phase = %+v", phase)
	}
	if len(phase.Errors) != 1 {
		t.Fatalf("errors = %+v", phase.Errors)
	}
}

func TestLoadMissingState(t *testing.T) {
	m, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if m.Status != StatusPending || m.Phases == nil {
		t.Fatalf("missing state = %+v", m)
	}
}

func TestFinishPhaseSuccess(t *testing.T) {
	m := New(false)
	m.StartPhase("wiki")
	m.FinishPhase("wiki", 3, 3, 0, 0, "", nil)
	if m.Phases["wiki"].Status != StatusCompleted {
		t.Fatalf("phase = %+v", m.Phases["wiki"])
	}
}

func TestFinishPhaseSkipped(t *testing.T) {
	m := New(false)
	m.StartPhase("notes")
	m.FinishPhase("notes", 25, 25, 0, 16, "why", nil)
	path := filepath.Join(t.TempDir(), "migration.yaml")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Phases["notes"]; got.Skipped != 16 || got.SkipReason != "why" {
		t.Fatalf("phase = %+v, want 16 skipped and why", got)
	}
}

// A dry-run after a real run keeps the real run as LastExecute, and the next
// real run continues from that record, never from the dry-run's counts.
func TestBeginKeepsLastExecute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.yaml")
	real := Begin(&Migration{Phases: map[string]*Phase{}}, false)
	real.StartPhase("issues")
	real.FinishPhase("issues", 5, 5, 0, 0, "", nil)
	real.Finish(false)
	if err := real.Save(path); err != nil {
		t.Fatal(err)
	}

	saved, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	dry := Begin(saved, true)
	dry.StartPhase("issues")
	dry.FinishPhase("issues", 9, 9, 0, 0, "", nil)
	dry.Finish(false)
	if err := dry.Save(path); err != nil {
		t.Fatal(err)
	}

	saved, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.DryRun || saved.Phases["issues"].Total != 9 {
		t.Fatalf("top-level run = %+v, want the dry-run", saved)
	}
	last := saved.LastExecuteRun()
	if last == nil || last.DryRun || last.Status != StatusCompleted || last.Phases["issues"].Total != 5 {
		t.Fatalf("last execute = %+v", last)
	}

	// A second dry-run still keeps the same real run.
	if again := Begin(saved, true); again.LastExecute == nil || again.LastExecute.Phases["issues"].Total != 5 {
		t.Fatalf("second dry-run lost the real run: %+v", again.LastExecute)
	}

	next := Begin(saved, false)
	if next.DryRun || next.LastExecute != nil || next.Status != StatusRunning || next.Phases["issues"].Total != 5 {
		t.Fatalf("next real run = %+v, want it to continue from the real run", next)
	}
}

func TestBeginWithoutRealRun(t *testing.T) {
	for _, saved := range []*Migration{
		{Status: StatusPending, Phases: map[string]*Phase{}},
		// An old file whose last run was a dry-run: its counts must not leak into a real run.
		{Status: StatusCompleted, DryRun: true, Phases: map[string]*Phase{"issues": {Status: StatusCompleted, Total: 9}}},
	} {
		if got := Begin(saved, false); len(got.Phases) != 0 || got.DryRun {
			t.Fatalf("real run from %+v = %+v", saved, got)
		}
		if got := Begin(saved, true); got.LastExecute != nil || saved.LastExecuteRun() != nil {
			t.Fatalf("dry-run from %+v invented a real run", saved)
		}
	}
}

// Files written before last_execute existed still load.
func TestLoadOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.yaml")
	old := "status: completed\ndry_run: false\nstarted_at: 2026-11-09T13:00:00Z\nphases:\n  issues:\n    status: completed\n    total: 3\n    completed: 3\n    failed: 0\n"
	if err := os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if last := m.LastExecuteRun(); last == nil || last.Phases["issues"].Total != 3 {
		t.Fatalf("last execute = %+v", last)
	}
}

func TestRanOn(t *testing.T) {
	a := &Target{Key: "1@t1", URL: "https://gitlab.test", ID: 1, Path: "g/a"}
	for _, tc := range []struct {
		name    string
		ran     *Target
		current Target
		want    bool
	}{
		{"same path", a, Target{URL: a.URL, Path: "G/a"}, true},
		{"other path", a, Target{URL: a.URL, Path: "g/b"}, false},
		{"same id", a, Target{URL: a.URL, ID: 1, Path: "old/name"}, true},
		{"other id", a, Target{URL: a.URL, ID: 2, Path: "g/a"}, false},
		{"other instance", a, Target{URL: "https://other.test", Path: "g/a"}, false},
		{"renamed, same key", a, Target{Key: "1@t1", URL: a.URL, Path: "g/new"}, true},
		{"recreated at the same path", a, Target{Key: "2@t2", URL: a.URL, Path: "g/a"}, false},
		{"run without a target", nil, Target{Key: "2@t2", URL: a.URL, Path: "g/b"}, true},
	} {
		if got := (&Migration{Target: tc.ran}).RanOn(tc.current); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRanWith(t *testing.T) {
	at := func(hour int) *time.Time {
		v := time.Date(2026, 11, 9, hour, 0, 0, 5, time.UTC)
		return &v
	}
	for _, tc := range []struct {
		name    string
		run     Migration
		current *time.Time
		want    bool
	}{
		{"same export", Migration{ExportStartedAt: at(1), FinishedAt: at(2)}, at(1), true},
		{"newer export", Migration{ExportStartedAt: at(1), FinishedAt: at(2)}, at(3), false},
		{"export started during the run", Migration{ExportStartedAt: at(1), FinishedAt: at(3)}, at(2), false},
		{"no export recorded", Migration{ExportStartedAt: at(1)}, nil, true},
		{"old run, export before it", Migration{FinishedAt: at(2)}, at(1), true},
		{"old run, export after it", Migration{FinishedAt: at(2)}, at(3), false},
	} {
		if got := tc.run.RanWith(tc.current); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
