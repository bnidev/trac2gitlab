package references

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestQuotedChangesets(t *testing.T) {
	const hg, git = "1f0c3a5b7d9e2f4a6b8c0d1e3f5a7b9c1d2e4f60", "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"
	path := filepath.Join(t.TempDir(), "changesets.json")
	if err := os.WriteFile(path, []byte(`{"changesets":{"`+hg+`":"`+git+`","160":"`+git+`","`+git+`":""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() *Refs {
		r, err := Load(Options{Enabled: true, ChangesetsFile: path, BaseURL: "https://gl", ProjectPath: "g/p"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	const link = "(https://gl/g/p/-/commit/" + git + ")"
	for in, want := range map[string]string{
		`[changeset:"` + hg + `/repo" 160:1f0c]`:     "[160:1f0c]" + link,
		`[changeset:"` + hg + `" a b]`:               "[a b]" + link,
		`[changeset:"` + hg + `/repo"]`:              "[1f0c3a5b]" + link,
		`[changeset:'1f0c3a5b7d9e/repo' x]`:          "[x]" + link,
		`[changeset:"160/repo" 160]`:                 "[160]" + link,
		`see changeset:"160/repo", ok`:               "see [160]" + link + ", ok",
		`[changeset:"161/repo" 161]`:                 "",
		`[changeset:"` + git + `/repo" empty value]`: "",
		`!changeset:"160/repo"`:                      "",
		`![changeset:"160/repo" 160]`:                "",
		`trac:changeset:"160/repo"`:                  "",
		"`[changeset:\"160/repo\" 160]`":             "",
		`[[Macro(changeset:"160")]]`:                 "",
	} {
		r := load()
		linked := []string{git}
		if want == "" {
			want, linked = in, nil
		}
		if got := r.Rewrite(in); got != want || !slices.Equal(r.LinkedCommits(), linked) {
			t.Errorf("Rewrite(%s)\n got %s, commits %q\nwant %s", in, got, r.LinkedCommits(), want)
		}
	}
	for in, want := range map[string]bool{
		`In [changeset:"` + hg + `/repo" x]:`:                         true,
		`In [changeset:"161/repo" x]: [changeset:"160/repo" 160]`:     false, // the first one counts
		`In [changeset:1f0c3a5b7d9e x]: and [changeset:"161/repo" y]`: true,
		"no reference": false,
	} {
		if got := load().HasCommit(in); got != want {
			t.Errorf("HasCommit(%s) = %v", in, got)
		}
	}
}
