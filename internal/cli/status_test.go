package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/state"
)

func TestNextStep(t *testing.T) {
	dir := t.TempDir()

	cases := []struct {
		name string
		run  *state.Migration
		want string
	}{
		{"empty", &state.Migration{Status: state.StatusPending}, "preflight"},
		{"running", &state.Migration{Status: state.StatusRunning}, "running"},
		{"failed", &state.Migration{Status: state.StatusFailed, Phases: map[string]*state.Phase{"issues": {}}}, "rerun"},
		{"dry-run", &state.Migration{Status: state.StatusCompleted, DryRun: true, Phases: map[string]*state.Phase{"issues": {}}}, "execute"},
		{"completed", &state.Migration{Status: state.StatusCompleted, Phases: map[string]*state.Phase{"issues": {}}}, "patch"},
		{"dry-run after execute", &state.Migration{Status: state.StatusCompleted, DryRun: true, Phases: map[string]*state.Phase{"issues": {}},
			LastExecute: &state.Migration{Status: state.StatusCompleted, Phases: map[string]*state.Phase{"issues": {}}}}, "patch"},
		{"dry-run after failed execute", &state.Migration{Status: state.StatusCompleted, DryRun: true, Phases: map[string]*state.Phase{"issues": {}},
			LastExecute: &state.Migration{Status: state.StatusFailed, Phases: map[string]*state.Phase{"issues": {}}}}, "--execute"},
		{"dry-run after interrupted execute", &state.Migration{Status: state.StatusCompleted, DryRun: true, Phases: map[string]*state.Phase{"issues": {}},
			LastExecute: &state.Migration{Status: state.StatusRunning, Phases: map[string]*state.Phase{"issues": {}}}}, "interrupted"},
	}
	for _, tc := range cases {
		if got := nextStep(dir, tc.run); !strings.Contains(got, tc.want) {
			t.Errorf("%s: nextStep = %q, want substring %q", tc.name, got, tc.want)
		}
	}

	if err := os.MkdirAll(filepath.Join(dir, "reports"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reports", "validation.md"), []byte("STATUS: PASS"), 0644); err != nil {
		t.Fatal(err)
	}
	completed := &state.Migration{Status: state.StatusCompleted, Phases: map[string]*state.Phase{"issues": {}}}
	if got := nextStep(dir, completed); !strings.Contains(got, "validation") {
		t.Fatalf("nextStep = %q, want validation", got)
	}
	later := time.Now().Add(time.Hour)
	completed.FinishedAt = &later
	if got := nextStep(dir, completed); !strings.Contains(got, "then validate") {
		t.Fatalf("nextStep = %q after a newer execute, want validate again", got)
	}
}

func TestMode(t *testing.T) {
	if mode(true) != "dry-run" || mode(false) != "execute" {
		t.Fatalf("mode = %q/%q", mode(true), mode(false))
	}
}
