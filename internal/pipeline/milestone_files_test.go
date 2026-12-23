package pipeline

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every milestone gets its own file, also when a file of an older version, which
// wrote "/" as "-", is already there.
func TestExportMilestoneFiles(t *testing.T) {
	const oldFile = "milestone-A-B.json"
	for _, tt := range []struct {
		name       string
		milestones []string
		old        map[string]string // files of an older version
		want       string            // files after the export
	}{
		{name: "slash and dash", milestones: []string{"A/B", "A-B"}, want: "milestone-A%2FB.json milestone-A-B.json"},
		{name: "dash first", milestones: []string{"A-B", "A/B"}, want: "milestone-A%2FB.json milestone-A-B.json"},
		{name: "name that looks escaped", milestones: []string{"A/B", "A%2FB"}, want: "milestone-A%252FB.json milestone-A%2FB.json"},
		{name: "old file", milestones: []string{"A/B"}, old: map[string]string{oldFile: `{"name":"A/B"}`}, want: "milestone-A%2FB.json"},
		{name: "old file with a percent sign", milestones: []string{"50%"}, old: map[string]string{"milestone-50%.json": `{"name":"50%"}`}, want: "milestone-50%25.json"},
		{name: "old file of the slash name", milestones: []string{"A-B", "A/B"}, old: map[string]string{oldFile: `{"name":"A/B"}`}, want: "milestone-A%2FB.json milestone-A-B.json"},
		{name: "old file of the dash name", milestones: []string{"A/B", "A-B"}, old: map[string]string{oldFile: `{"name":"A-B"}`}, want: "milestone-A%2FB.json milestone-A-B.json"},
		{name: "old file cut off", milestones: []string{"A/B"}, old: map[string]string{oldFile: `{"name":"A`}, want: "milestone-A%2FB.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newTracWorld()
			w.milestones = tt.milestones
			cfg := w.config(t)
			dir := filepath.Join(cfg.ExportOptions.ExportDir, "milestones")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			for name, body := range tt.old {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			// The second export must change nothing.
			for range 2 {
				if err := Export(cfg, nil); err != nil {
					t.Fatal(err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				var files []string
				for _, e := range entries {
					files = append(files, e.Name())
				}
				if got := strings.Join(files, " "); got != tt.want {
					t.Fatalf("files = %s, want %s", got, tt.want)
				}
			}

			g := &gitlabWorld{}
			g.serve(t, cfg)
			if _, err := Migrate(cfg, nil); err != nil {
				t.Fatal(err)
			}
			slices.Sort(g.created)
			if want := slices.Sorted(slices.Values(tt.milestones)); !slices.Equal(g.created, want) {
				t.Errorf("created %q, want %q", g.created, want)
			}
		})
	}
}
