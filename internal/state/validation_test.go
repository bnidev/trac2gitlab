package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadValidation(t *testing.T) {
	dir := t.TempDir()
	started := time.Date(2026, 11, 9, 12, 0, 0, 5, time.UTC)
	written := started.Add(time.Hour)
	if err := SaveValidation(dir, Validation{Target: &Target{Key: "1@t1"}, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	if v := LoadValidation(dir); v != nil {
		t.Fatalf("a record without a report: %+v", v)
	}

	report := filepath.Join(dir, "reports", "validation.md")
	if err := os.MkdirAll(filepath.Dir(report), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(report, []byte("STATUS: PASS\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(report, written, written); err != nil {
		t.Fatal(err)
	}
	if v := LoadValidation(dir); v == nil || v.Target == nil || v.Target.Key != "1@t1" || !v.StartedAt.Equal(started) {
		t.Fatalf("saved record: %+v", v)
	}

	record := filepath.Join(dir, "state", "validation.yaml")
	if err := os.WriteFile(record, []byte("{not yaml"), 0644); err != nil {
		t.Fatal(err)
	}
	if v := LoadValidation(dir); v == nil || v.Target != nil || !v.StartedAt.Equal(written) {
		t.Fatalf("unreadable record: %+v", v)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if v := LoadValidation(dir); v == nil || v.Target != nil || !v.StartedAt.Equal(written) {
		t.Fatalf("report from an older version: %+v", v)
	}
}

func TestValidationOutdated(t *testing.T) {
	at := func(hour int) *time.Time {
		v := time.Date(2026, 11, 9, hour, 0, 0, 0, time.UTC)
		return &v
	}
	a := &Target{Key: "1@t1", URL: "https://gitlab.test", ID: 1, Path: "g/a"}
	b := &Target{Key: "2@t2", URL: "https://gitlab.test", ID: 2, Path: "g/b"}
	ran := func(target *Target, finished *time.Time) *Migration {
		return &Migration{Status: StatusCompleted, Target: target, FinishedAt: finished}
	}
	interrupted := &Migration{Status: StatusRunning, Target: a, FinishedAt: at(2)}
	for _, tc := range []struct {
		name    string
		checked *Target // the validation started at 3
		last    *Migration
		export  *time.Time
		current *Target
		want    string // "" when it counts
	}{
		{"same target", a, ran(a, at(2)), at(1), a, ""},
		{"same target, renamed", a, ran(a, at(2)), at(1), &Target{Key: "1@t1", URL: "https://new.test", Path: "g/new"}, ""},
		{"other target configured", a, ran(a, at(2)), at(1), b, "g/a on https://gitlab.test"},
		{"executed into the other target", a, ran(b, at(4)), at(1), b, "g/a on https://gitlab.test"},
		{"no recorded run, same target", a, nil, nil, a, ""},
		{"no recorded run, other target", a, nil, nil, b, "g/a on https://gitlab.test"},
		{"configured target unknown", a, ran(a, at(2)), at(1), nil, ""},
		{"newer execute into the same target", a, ran(a, at(4)), at(1), a, "last execute is newer"},
		{"interrupted execute", a, interrupted, at(1), a, "did not finish"},
		{"newer export", a, ran(a, at(2)), at(4), a, "export is newer"},
		{"old report", nil, ran(a, at(2)), at(1), a, ""},
		{"old report, other target configured", nil, ran(a, at(2)), at(1), b, "g/a on https://gitlab.test"},
		{"old report, executed into the other target", nil, ran(b, at(4)), at(1), b, "last execute is newer"},
		{"old report, run without a target", nil, ran(nil, at(2)), at(1), b, ""},
		{"old report, no recorded run", nil, nil, nil, b, ""},
	} {
		got := (&Validation{Target: tc.checked, StartedAt: *at(3)}).Outdated(tc.last, tc.export, tc.current)
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
