package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/state"
)

// TestMigrateReportsSteps: a run reports every enabled phase as pending, then
// the running phase's counter, then its result (#86).
func TestMigrateReportsSteps(t *testing.T) {
	cfg := fakeProject(t)
	cfg.DryRun = true
	cfg.ImportOptions.ImportMilestones, cfg.ImportOptions.ImportWiki = true, true
	if err := os.MkdirAll(filepath.Join(cfg.ExportOptions.ExportDir, "milestones"), 0755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		base := filepath.Join(cfg.ExportOptions.ExportDir, "wiki", fmt.Sprintf("Page%d.v1", i))
		meta := fmt.Sprintf(`{"name":"Page%d","version":1}`, i)
		if err := os.WriteFile(base+".json", []byte(meta), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(base+".md", []byte("text"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var got []Step
	progress := &Progress{Step: func(s Step) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, s)
	}}
	if _, err := Migrate(cfg, progress); err != nil {
		t.Fatal(err)
	}
	if cfg.Progress != nil {
		t.Error("cfg.Progress still set after the run")
	}

	if len(got) < 2 || got[0] != (Step{Name: "milestones", Status: state.StatusPending}) || got[1] != (Step{Name: "wiki", Status: state.StatusPending}) {
		t.Fatalf("first steps = %+v, want milestones and wiki pending", got)
	}
	var counts []int
	for _, s := range got {
		if s.Name == "wiki" && s.Status == state.StatusRunning && s.Total > 0 {
			if s.Total != 3 {
				t.Errorf("running wiki total = %d, want 3", s.Total)
			}
			counts = append(counts, s.Done)
		}
	}
	if fmt.Sprint(counts) != "[0 1 2]" {
		t.Errorf("wiki counter = %v, want [0 1 2]", counts)
	}
	last := got[len(got)-1]
	if want := (Step{Name: "wiki", Status: state.StatusCompleted, Done: 3, Total: 3}); last != want {
		t.Errorf("last step = %+v, want %+v", last, want)
	}
}

// TestTrackStopReturnsLastCount: export steps report no result, so their final
// count is the last counter seen while they ran.
func TestTrackStopReturnsLastCount(t *testing.T) {
	cfg := fakeProject(t)
	var got []Step
	p := &Progress{Step: func(s Step) { got = append(got, s) }}
	stop := p.track(cfg, "tickets")
	cfg.ReportProgress(1, 4)
	cfg.ReportProgress(4, 4)
	done, total := stop()
	cfg.ReportProgress(9, 9) // after stop: not routed to the step
	if done != 4 || total != 4 || len(got) != 3 {
		t.Fatalf("done=%d total=%d steps=%+v", done, total, got)
	}
	var nilProgress *Progress
	nilStop := nilProgress.track(cfg, "tickets") // a nil Progress must be safe
	cfg.ReportProgress(1, 1)
	nilStop()
}
