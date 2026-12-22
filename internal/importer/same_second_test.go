package importer

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
)

const sameSecond = "2020-01-03T00:00:00Z"

func commentTime() time.Time { return time.Date(2020, 1, 3, 0, 0, 0, 0, time.UTC) }

// numbered is a comment by bob in the same second as all others. Its number is
// the OldValue in the export, "" for none.
type numbered struct{ number, text string }

func writeComments(t *testing.T, cfg *config.Config, comments ...numbered) {
	t.Helper()
	var list []string
	for _, c := range comments {
		list = append(list, fmt.Sprintf(`{"Time":%q,"Author":"bob","Field":"comment","OldValue":%q,"NewValue":%q}`, sameSecond, c.number, c.text))
	}
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), `{"ID":1,"Comments":[`+strings.Join(list, ",")+`]}`)
}

// legacyRecord is a record as older versions wrote it, without a number.
func legacyRecord(noteID int64, author, text string) map[string]any {
	at := commentTime()
	return map[string]any{"key": noteKey(1, at, author, text), "ticket_id": 1, "note_id": noteID, "author": author, "author_id": 5, "created_at": sameSecond}
}

func writeRecords(t *testing.T, cfg *config.Config, records ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"notes": records})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json"), string(data))
}

func noteTexts(fake *fakeTarget) []string {
	texts := []string{}
	for _, note := range fake.notes {
		texts = append(texts, note.Body)
	}
	return texts
}

// Every comment has its own note after any number of runs, and a new export
// changes the note of the comment that changed.
func TestCommentsOfOneSecond(t *testing.T) {
	a, b := numbered{"1", "a"}, numbered{"1.2", "b"}
	for _, tc := range []struct {
		name        string
		first, next []numbered // exports; no next for an unchanged one
		want        []string   // notes in the order of their IDs
		puts        int
	}{
		{name: "two texts", first: []numbered{a, b}, want: []string{"a", "b"}},
		{name: "same text", first: []numbered{a, {"2", "a"}}, want: []string{"a", "a"}},
		{name: "same text, no numbers", first: []numbered{{"", "a"}, {"", "a"}, {"", "a"}}, want: []string{"a", "a", "a"}},
		{name: "same number", first: []numbered{a, {"1", "b"}}, want: []string{"a", "b"}},
		{name: "one changed", first: []numbered{a, b}, next: []numbered{a, {"1.2", "b2"}}, want: []string{"a", "b2"}, puts: 1},
		{name: "both changed", first: []numbered{a, b}, next: []numbered{{"1", "a2"}, {"1.2", "b2"}}, want: []string{"a2", "b2"}, puts: 2},
		{name: "both changed, other order", first: []numbered{a, b}, next: []numbered{{"1.2", "b2"}, {"1", "a2"}}, want: []string{"a2", "b2"}, puts: 2},
		{name: "both changed, no numbers", first: []numbered{{"", "a"}, {"", "b"}}, next: []numbered{{"", "a2"}, {"", "b2"}}, want: []string{"a2", "b2"}, puts: 2},
		{name: "one of the same number changed", first: []numbered{a, {"1", "b"}}, next: []numbered{{"1", "a2"}, {"1", "b"}}, want: []string{"a2", "b"}, puts: 1},
		{name: "one takes the text of the other", first: []numbered{a, b}, next: []numbered{{"1", "b"}, {"1.2", "c"}}, want: []string{"b", "c"}, puts: 2},
		{name: "one of the same text changed", first: []numbered{a, {"2", "a"}}, next: []numbered{{"1", "a2"}, {"2", "a"}}, want: []string{"a2", "a"}, puts: 1},
		{name: "one deleted, one changed", first: []numbered{a, b}, next: []numbered{{"1.2", "b2"}}, want: []string{"a", "b2"}, puts: 1},
		{name: "one more", first: []numbered{b}, next: []numbered{a, b}, want: []string{"b", "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTarget{}
			client, cfg := userLookupFixture(t, fake, &lookupFault{})
			run := func(comments []numbered) {
				t.Helper()
				before := noteTexts(fake)
				cfg.DryRun = true
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || res.Completed != len(comments) || !slices.Equal(noteTexts(fake), before) {
					t.Fatalf("dry-run: %+v, %v, notes %q", res, err, noteTexts(fake))
				}
				cfg.DryRun = false
				for range 2 {
					if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || res.Completed != len(comments) {
						t.Fatalf("%+v, %v", res, err)
					}
				}
			}
			writeComments(t, cfg, tc.first...)
			run(tc.first)
			if len(fake.notes) != len(tc.first) || fake.notePuts != 0 {
				t.Fatalf("first export: notes %q after %d updates", noteTexts(fake), fake.notePuts)
			}
			if tc.next != nil {
				writeComments(t, cfg, tc.next...)
				run(tc.next)
			}
			if got := noteTexts(fake); !slices.Equal(got, tc.want) || fake.notePuts != tc.puts {
				t.Fatalf("notes %q after %d updates, want %q after %d", got, fake.notePuts, tc.want, tc.puts)
			}
			// The patch step sets the author of every note.
			if rows, _, err := BuildAuthorPatch(cfg, client); err != nil || len(rows) != len(tc.want) {
				t.Fatalf("author patch: %+v, %v", rows, err)
			}
		})
	}
}

// A project imported by an older version: the missing note is added, and the
// other one is not touched.
func TestRerunAddsTheNoteAnOlderVersionLost(t *testing.T) {
	a, b := numbered{"1", "a"}, numbered{"2", "b"}
	bob := func(noteID int64, text string) map[string]any { return legacyRecord(noteID, "bob", text) }
	for _, tc := range []struct {
		name     string
		notes    []string
		records  []map[string]any
		comments []numbered
		want     []string
		puts     int
	}{
		{"second replaced first", []string{"b"}, []map[string]any{bob(1, "b")}, []numbered{a, b}, []string{"b", "a"}, 0},
		{"first came back in a rerun", []string{"a"}, []map[string]any{bob(1, "a")}, []numbered{a, b}, []string{"a", "b"}, 0},
		{"same text", []string{"a"}, []map[string]any{bob(1, "a")}, []numbered{a, {"2", "a"}}, []string{"a", "a"}, 0},
		{"both changed since", []string{"b"}, []map[string]any{bob(1, "b")}, []numbered{{"1", "a2"}, {"2", "b2"}}, []string{"a2", "b2"}, 1},
		{"nothing lost, one changed", []string{"a", "b"}, []map[string]any{bob(1, "a"), bob(2, "b")}, []numbered{{"1", "a2"}, b}, []string{"a2", "b"}, 1},
		{"one note for the same text of two authors", []string{"b"}, []map[string]any{bob(1, "b"), legacyRecord(1, "ann", "b")}, []numbered{a, b}, []string{"b", "a"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTarget{}
			for i, text := range tc.notes {
				fake.notes = append(fake.notes, fakeNote{ID: int64(i + 1), Body: text, CreatedAt: commentTime()})
			}
			client, cfg := userLookupFixture(t, fake, &lookupFault{})
			writeRecords(t, cfg, tc.records...)
			writeComments(t, cfg, tc.comments...)
			for range 2 {
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || res.Completed != len(tc.comments) {
					t.Fatalf("%+v, %v", res, err)
				}
			}
			if got := noteTexts(fake); !slices.Equal(got, tc.want) || fake.notePuts != tc.puts {
				t.Fatalf("notes %q after %d updates, want %q after %d", got, fake.notePuts, tc.want, tc.puts)
			}
		})
	}
}

// GitLab stores a note or a change, but its answer is lost, or the run dies
// before it is recorded. The next run neither repeats nor skips a comment.
func TestLostAnswerWithCommentsOfOneSecond(t *testing.T) {
	for _, texts := range [][2]string{{"a", "b"}, {"a", "a"}} {
		t.Run(texts[0]+texts[1], func(t *testing.T) {
			fake := &fakeTarget{}
			client, cfg := userLookupFixture(t, fake, &lookupFault{})
			run := func(failed int) {
				t.Helper()
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != failed || res.Completed != 2-failed {
					t.Fatalf("%+v, %v; want %d failed", res, err, failed)
				}
			}
			check := func(want ...string) {
				t.Helper()
				if got := noteTexts(fake); !slices.Equal(got, want) {
					t.Fatalf("notes %q, want %q", got, want)
				}
			}
			writeComments(t, cfg, numbered{"1", texts[0]}, numbered{"2", texts[1]})
			fake.loseAnswer = true
			run(1)
			run(0)
			run(0)
			check(texts[0], texts[1])

			writeComments(t, cfg, numbered{"1", "a2"}, numbered{"2", "b2"})
			fake.loseAnswer = true
			run(1)
			run(0)
			run(0)
			check("a2", "b2")

			// Both notes are there, but only the second was recorded.
			writeRecords(t, cfg, legacyRecord(2, "bob", "b2"))
			run(0)
			check("a2", "b2")
		})
	}
}

// Notes that were never recorded are taken over one by one, also when two
// authors wrote the same text.
func TestUnrecordedNoteIsTakenOverOnce(t *testing.T) {
	fake := &fakeTarget{notes: []fakeNote{{ID: 1, Body: "+1", CreatedAt: commentTime()}}}
	client, cfg := userLookupFixture(t, fake, &lookupFault{})
	writeFixture(t, cfg.ImportOptions.UsersFile, bobMapped+"  ann:\n    trac_username: ann\n    gitlab: bob.gl\n")
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), `{"ID":1,"Comments":[
		{"Time":"`+sameSecond+`","Author":"bob","Field":"comment","OldValue":"1","NewValue":"+1"},
		{"Time":"`+sameSecond+`","Author":"ann","Field":"comment","OldValue":"2","NewValue":"+1"}]}`)
	for range 2 {
		if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 2 {
			t.Fatalf("%+v, %v", res, err)
		}
		if got := noteTexts(fake); !slices.Equal(got, []string{"+1", "+1"}) {
			t.Fatalf("notes %q", got)
		}
	}
	// An older version recorded the first note for both.
	fake.notes = fake.notes[:1]
	writeRecords(t, cfg, legacyRecord(1, "bob", "+1"), legacyRecord(1, "ann", "+1"))
	if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 2 || len(fake.notes) != 2 {
		t.Fatalf("%+v, %v, notes %q", res, err, noteTexts(fake))
	}
}
