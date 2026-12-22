package pipeline

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

func TestMakeMappingDir(t *testing.T) {
	outside := t.TempDir()
	tests := []struct {
		name     string
		file     string // references.changesets_file
		disabled bool
		want     string // folder that must exist afterwards, "" for none
	}{
		{name: "default", file: "mappings/hg-changesets.json", want: "mappings"},
		{name: "other folder in the project", file: "maps/c.json", want: "maps"},
		{name: "project folder itself", file: "c.json"},
		{name: "references off", file: "mappings/hg-changesets.json", disabled: true},
		{name: "absolute path outside", file: filepath.Join(outside, "new", "c.json")},
		{name: "relative path outside", file: "../new/c.json"},
		{name: "through a link to outside", file: "link/new/c.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "demo")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			file := tt.file
			if !filepath.IsAbs(file) {
				file = filepath.Join(dir, file)
			}
			cfg := &config.Config{ProjectDir: dir, References: config.ReferenceOptions{Enabled: !tt.disabled, ChangesetsFile: file}}
			makeMappingDir(cfg)
			makeMappingDir(cfg) // a second export finds the folder

			want := []string{"link"}
			if tt.want != "" {
				want = append(want, tt.want)
			}
			assertEntries(t, dir, want...)
			assertEntries(t, parent, "demo")
			assertEntries(t, outside)
		})
	}
}

func assertEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(want) {
		t.Errorf("%s holds %v, want %q", dir, entries, want)
		return
	}
	for i, e := range entries {
		if e.Name() != want[i] {
			t.Errorf("%s holds %v, want %q", dir, entries, want)
		}
	}
}
