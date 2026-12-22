package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

const (
	commentRefs  = "see attachment:a.txt, [attachment:\"b.txt\" the file] and `attachment:a.txt`"
	commentLinks = "see [a.txt](/uploads/1/file), [the file](/uploads/2/file) and `attachment:a.txt`"
	annFooter    = "\n\n---\n_Originally by ann at 2020-01-03T00:00:00Z_"
)

// noteAttachmentsFixture exports a ticket with two files and a comment that
// refers to both. The files in missing are not in the export directory.
func noteAttachmentsFixture(t *testing.T, fake *fakeTarget, missing ...string) (*gitlab.Client, *config.Config, func()) {
	t.Helper()
	client, cfg := targetFixture(t, fake.mux())
	cfg.ImportOptions.ImportAttachments = true
	dir := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
	body, _ := json.Marshal(commentRefs)
	writeFixture(t, filepath.Join(dir, "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
		"Attributes":{"summary":"T","description":"text"},"Attachments":[{"Filename":"a.txt"},{"Filename":"b.txt"}],
		"Comments":[{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":`+string(body)+`}]}`)
	for _, name := range []string{"a.txt", "b.txt"} {
		writeFixture(t, filepath.Join(dir, "attachments", "1", name), name)
	}
	for _, name := range missing {
		if err := os.Remove(filepath.Join(dir, "attachments", "1", name)); err != nil {
			t.Fatal(err)
		}
	}
	return client, cfg, func() {
		t.Helper()
		for _, phase := range []func(*gitlab.Client, *config.Config) (Result, error){ImportIssues, ImportNotes, ImportAttachments} {
			if res, err := phase(client, cfg); err != nil || (res.Failed != 0 && len(missing) == 0) {
				t.Fatalf("%+v, %v", res, err)
			}
		}
	}
}

func wantNote(t *testing.T, fake *fakeTarget, body string, puts int) {
	t.Helper()
	if len(fake.notes) != 1 || fake.notes[0].Body != body || fake.notePuts != puts {
		t.Fatalf("notes = %+v after %d updates\nwant one %q after %d", fake.notes, fake.notePuts, body, puts)
	}
	if got := fake.notes[0].CreatedAt.UTC().Format("2006-01-02"); got != "2020-01-03" {
		t.Fatalf("created_at = %s", got)
	}
}

// A comment has its links from the start, so it is never edited, and each file
// is uploaded once.
func TestCommentAttachmentsAreLinkedOnCreate(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	_, cfg, run := noteAttachmentsFixture(t, fake)
	run()
	description, updates := fake.issue["description"], fake.updates
	for range 2 {
		wantNote(t, fake, commentLinks+annFooter, 0)
		if fake.uploads != 2 || fake.updates != updates || fake.issue["description"] != description {
			t.Fatalf("%d uploads, %d issue updates, description %q", fake.uploads, fake.updates-updates, fake.issue["description"])
		}
		run()
	}
	if !strings.Contains(description.(string), "/uploads/1/file") || !strings.Contains(description.(string), "/uploads/2/file") {
		t.Errorf("the description must still list files only named in a comment: %q", description)
	}
	cfg.DryRun = true
	run()
	wantNote(t, fake, commentLinks+annFooter, 0)
}

func TestCommentAttachmentsDryRunWritesNothing(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg, _ := noteAttachmentsFixture(t, fake)
	cfg.DryRun = true
	if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.ExportOptions.ExportDir, "trac-attachments.json")); fake.uploads != 0 || len(fake.notes) != 0 || !os.IsNotExist(err) {
		t.Fatalf("%d uploads, notes %+v, mapping %v", fake.uploads, fake.notes, err)
	}
}

// With attachments off nothing is uploaded, also not for a comment.
func TestCommentAttachmentsOff(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg, _ := noteAttachmentsFixture(t, fake)
	cfg.ImportOptions.ImportAttachments = false
	if _, err := ImportNotes(client, cfg); err != nil || fake.uploads != 0 {
		t.Fatalf("%d uploads, %v", fake.uploads, err)
	}
	wantNote(t, fake, commentRefs+annFooter, 0)
}

// Notes of an earlier version get their links once, and keep the footer or the
// patched author. What people changed in GitLab stays.
func TestCommentAttachmentsOnRerun(t *testing.T) {
	for name, tc := range map[string]struct {
		note, want string
		puts       int
	}{
		"imported as text":     {commentRefs + annFooter, commentLinks + annFooter, 1},
		"author patched since": {commentRefs, commentLinks, 1},
		"edited in GitLab":     {commentRefs + " (edited)", commentRefs + " (edited)", 0},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeTarget{milestoneState: "active"}
			_, cfg, run := noteAttachmentsFixture(t, fake)
			run()
			fake.notes[0].Body = tc.note
			cfg.DryRun = true
			run()
			wantNote(t, fake, tc.note, 0)
			cfg.DryRun = false
			run()
			run()
			wantNote(t, fake, tc.want, tc.puts)
		})
	}
}

// A comment whose file cannot be uploaded is still imported. Once the file is
// there, a rerun adds the link.
func TestCommentAttachmentUploadedLater(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg, run := noteAttachmentsFixture(t, fake, "b.txt")
	run()
	half := strings.Replace(commentLinks, "[the file](/uploads/2/file)", `[attachment:"b.txt" the file]`, 1)
	wantNote(t, fake, half+annFooter, 0)
	if res, err := ImportAttachments(client, cfg); err != nil || res.Failed != 1 {
		t.Fatalf("the attachments phase must report the file: %+v, %v", res, err)
	}
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "attachments", "1", "b.txt"), "b")
	run()
	run()
	wantNote(t, fake, commentLinks+annFooter, 1)
}

// GitLab stored a note but its answer was lost: the next run finds the note,
// also when its text has no links yet.
func TestUnrecordedCommentWithAttachments(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		puts int
	}{"with links": {commentLinks, 0}, "as text": {commentRefs, 1}} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeTarget{milestoneState: "active"}
			client, cfg, run := noteAttachmentsFixture(t, fake)
			fake.loseAnswer = true
			if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 1 {
				t.Fatalf("%+v, %v", res, err)
			}
			fake.notes[0].Body = tc.body + annFooter
			run()
			run()
			wantNote(t, fake, commentLinks+annFooter, tc.puts)
		})
	}
}

// An older version imported links to Trac objects as broken links. A rerun
// changes them to text, and still adds the attachment links.
func TestBrokenLinksInCommentOnRerun(t *testing.T) {
	const old = "[x](source:trunk/x.md) [gone](ticket:9.md) [the file](attachment:a.png.md)"
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg := targetFixture(t, fake.mux())
	cfg.References.Enabled = true
	cfg.ImportOptions.ImportAttachments = true
	writeKeptTicket(t, cfg, "", old)
	run := func() {
		t.Helper()
		if _, err := ImportIssues(client, cfg); err != nil {
			t.Fatal(err)
		}
		if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("%+v, %v", res, err)
		}
	}
	run()
	want := fake.notes[0].Body
	if !strings.HasPrefix(want, `[source:trunk/x x] [ticket:9 gone] [attachment:a.png the file]`) {
		t.Fatalf("note = %q", want)
	}
	fake.notes[0].Body = old + annFooter
	cfg.DryRun = true
	run()
	wantNote(t, fake, old+annFooter, 0)
	cfg.DryRun = false
	run()
	run()
	wantNote(t, fake, want, 1)
}
