package importer

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

const (
	hgA, gitA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "1111111111111111111111111111111111111111"
	hgB, gitB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "2222222222222222222222222222222222222222"
)

// The text of a changeset comment as this version exports it, and as an older
// one did, in both forms.
func changesetText(rev, message string) string {
	return fmt.Sprintf("In [changeset:%q %s]:\n\n%s", rev+"/repo", rev[:4], message)
}

func oldChangesetText(rev, message string) string {
	return fmt.Sprintf("In [changeset:%q %s]:\n{{{#!CommitTicketReference repository=\"repo\" revision=%q\n%s\n}}}", rev+"/repo", rev[:4], rev, message)
}

func fencedChangesetText(rev, message string) string {
	return fmt.Sprintf("In [changeset:%q %s]:\n```\n#!CommitTicketReference repository=\"repo\" revision=%q\n%s\n```", rev+"/repo", rev[:4], rev, message)
}

func changesetNote(git, label, message string) string {
	return "In [" + label + "](https://gl.example/g/p/-/commit/" + git + "):\n\n" + message
}

func changesetFixture(t *testing.T, fake *fakeTarget) (cfg *config.Config, setMapping func(string), run func(total, skipped int)) {
	t.Helper()
	client, cfg := targetFixture(t, fake.mux())
	fake.users = map[string]int64{"bob": 5}
	users := filepath.Join(t.TempDir(), "users.yaml")
	writeFixture(t, users, "users:\n  bob: {trac_username: bob, gitlab: bob}\n")
	cfg.ImportOptions.UsersFile = users
	cfg.References.Enabled = true
	cfg.References.ChangesetsFile = filepath.Join(t.TempDir(), "hg-changesets.json")
	setMapping = func(pairs string) { writeFixture(t, cfg.References.ChangesetsFile, `{"changesets":{`+pairs+`}}`) }
	run = func(total, skipped int) {
		t.Helper()
		// Links need the real URL form; the requests go to the client's server.
		linked := *cfg
		linked.GitLab.BaseURL, linked.GitLab.ProjectPath = "https://gl.example", "g/p"
		reason := ""
		if skipped > 0 {
			reason = LeftOutText(cfg, skipped)
		}
		res, err := ImportNotes(client, &linked)
		if err != nil || res.Total != total || res.Completed != total || res.Skipped != skipped || res.SkipReason != reason {
			t.Fatalf("result = %+v, %v; want %d of %d, %d skipped (%s)", res, err, total, total, skipped, reason)
		}
	}
	return cfg, setMapping, run
}

func wantTexts(t *testing.T, fake *fakeTarget, puts int, want ...string) {
	t.Helper()
	if got := noteTexts(fake); !slices.Equal(got, want) || fake.notePuts != puts {
		t.Fatalf("notes after %d updates (want %d):\n%s\nwant:\n%s", fake.notePuts, puts, strings.Join(got, "\n~\n"), strings.Join(want, "\n~\n"))
	}
}

// Changeset comments follow the mapping. Those of any export give the same
// notes, and none is added twice.
func TestChangesetComments(t *testing.T) {
	const pairA, pairB = `"` + hgA + `":"` + gitA + `"`, `"` + hgB + `":"` + gitB + `"`
	noteA, noteB := changesetNote(gitA, "aaaa", "fix [refs #1]\n\n\\/close"), changesetNote(gitB, "bbbb", "more")
	for name, export := range map[string]func(rev, message string) string{
		"new export": changesetText, "old export": oldChangesetText, "old export with a fence": fencedChangesetText,
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeTarget{issue: map[string]any{"id": 9, "iid": 1}}
			cfg, setMapping, run := changesetFixture(t, fake)
			write := func(export func(rev, message string) string) {
				writeComments(t, cfg, numbered{"1", export(hgA, "fix [refs #1]\n\n/close")}, numbered{"2", "by a person"}, numbered{"3", export(hgB, "more")})
			}
			write(export)

			run(1, 2) // no mapping file
			wantTexts(t, fake, 0, "by a person")
			setMapping(pairA) // only a part of the commits
			run(2, 1)
			wantTexts(t, fake, 0, "by a person", noteA)
			setMapping(pairA + "," + pairB)
			run(3, 0)
			run(3, 0)
			wantTexts(t, fake, 0, "by a person", noteA, noteB)

			write(changesetText) // exported again by this version
			run(3, 0)
			setMapping(pairB) // the notes stay
			run(3, 0)
			wantTexts(t, fake, 0, "by a person", noteA, noteB)
		})
	}
}

// Versions before this one recorded no comment numbers and imported no changeset
// comments. A record of theirs belongs to the comment of a person.
func TestChangesetCommentTakesNoOldRecord(t *testing.T) {
	fake := &fakeTarget{issue: map[string]any{"id": 9, "iid": 1}, notes: []fakeNote{{ID: 1, Body: "old text", CreatedAt: commentTime()}}}
	cfg, _, run := changesetFixture(t, fake)
	writeComments(t, cfg, numbered{"1", changesetText(hgA, "fix")}, numbered{"2", "new text"})
	writeRecords(t, cfg, legacyRecord(1, "bob", "old text"))
	run(1, 1)
	wantTexts(t, fake, 1, "new text")
}

func TestLeftOutText(t *testing.T) {
	cfg := &config.Config{}
	if got := LeftOutText(cfg, 2); got != "2 changeset comments not imported: references.enabled is false" {
		t.Error(got)
	}
	cfg.References.Enabled = true
	for n, want := range map[int]string{
		0:  "",
		1:  "1 changeset comment not imported: no Git commit in the mapping",
		16: "16 changeset comments not imported: no Git commit in the mapping",
	} {
		if got := LeftOutText(cfg, n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}
