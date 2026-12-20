package state

import (
	"strings"
	"testing"
)

func TestExportProblem(t *testing.T) {
	dir := t.TempDir()
	if got := ExportProblem(dir); got != "" {
		t.Fatalf("project without a record: %q", got)
	}
	for _, tc := range []struct {
		record Export
		want   string
	}{
		{Export{Status: StatusRunning}, "interrupted"},
		{Export{Status: StatusFailed, Error: "ticket #2: boom"}, "ticket #2"},
		{Export{Status: StatusCompleted}, ""},
	} {
		if err := SaveExport(dir, tc.record); err != nil {
			t.Fatal(err)
		}
		got := ExportProblem(dir)
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Fatalf("%s: %q, want %q", tc.record.Status, got, tc.want)
		}
	}
}
