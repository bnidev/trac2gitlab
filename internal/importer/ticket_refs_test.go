package importer

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// A project from the wizard has no mappings/trac-tickets.json. References must
// still become links, also when an older version already imported them as text.
func TestTicketReferencesWithoutMappingFile(t *testing.T) {
	const raw = "see ticket:1 and comment:2:ticket:1, not ticket:9 or `ticket:1`"
	const footer = "\n\n---\n_Originally by ann at 2020-01-03T00:00:00Z_"
	for _, tc := range []struct {
		name, description, note string // already in GitLab; empty: first run
		edited                  bool
	}{
		{name: "first run"},
		{name: "imported as text", description: raw, note: raw + footer},
		{name: "author patched since", description: raw, note: raw},
		{name: "note edited in GitLab", description: raw, note: raw + " (edited)", edited: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTarget{milestoneState: "active"}
			client, cfg := targetFixture(t, fake.mux())
			cfg.References.Enabled, cfg.GitLab.ProjectPath = true, "g/p"
			dir := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
			comment := `{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":"` + raw + `"}`
			writeFixture(t, filepath.Join(dir, "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
				"Attributes":{"summary":"T","description":"`+raw+`"},"Comments":[`+comment+`]}`)
			run := func() {
				t.Helper()
				if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
					t.Fatalf("issues: %+v, %v", res, err)
				}
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || res.Completed != 1 {
					t.Fatalf("notes: %+v, %v", res, err)
				}
			}
			if tc.note != "" {
				run() // records the note
				fake.issue["description"], fake.notes[0].Body = tc.description, tc.note
			}
			if tc.note != "" {
				cfg.DryRun = true
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 {
					t.Fatalf("dry-run: %+v, %v", res, err)
				}
				cfg.DryRun = false
				if fake.notes[0].Body != tc.note {
					t.Fatalf("dry-run changed the note: %q", fake.notes[0].Body)
				}
			}
			run()

			want := "see #1 and [comment 2 of #1](" + cfg.GitLab.BaseURL + "/g/p/-/issues/1), not ticket:9 or `ticket:1`"
			if got := fake.issue["description"].(string); !strings.HasPrefix(got, want) {
				t.Errorf("description = %q, want %q", got, want)
			}
			wantNote := want + strings.TrimPrefix(tc.note, raw)
			if tc.note == "" {
				wantNote = want + footer
			}
			if tc.edited {
				wantNote = tc.note
			}
			if len(fake.notes) != 1 || fake.notes[0].Body != wantNote {
				t.Errorf("notes = %+v, want one %q", fake.notes, wantNote)
			}
			puts := fake.notePuts
			run()
			if fake.notePuts != puts {
				t.Error("another run updated the note again")
			}
		})
	}
}

// Wiki pages use the same mapping, for new and already imported pages.
func TestWikiTicketReferences(t *testing.T) {
	var content string
	writes := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":1,"created_at":"2024-01-01T00:00:00Z"}`))
	})
	mux.HandleFunc("GET /api/v4/projects/1/wikis", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{"slug": "Page", "title": "Page", "content": content}})
	})
	mux.HandleFunc("PUT /api/v4/projects/1/wikis/Page", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		content, _ = in["content"].(string)
		writes++
		_, _ = w.Write([]byte(`{}`))
	})
	client, cfg := targetFixture(t, mux)
	cfg.References.Enabled = true
	content = "see ticket:1\n"
	meta, _ := json.Marshal(trac.WikiPage{Name: "Page", Version: 1})
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Page.v1.json"), string(meta))
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Page.v1.md"), content)
	for range 2 {
		if res, err := ImportWiki(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("%+v, %v", res, err)
		}
	}
	if content != "see #1\n" || writes != 1 {
		t.Fatalf("content %q after %d writes, want %q after 1", content, writes, "see #1\n")
	}
}

// Older versions made [#1#comment:2 x] of [ticket:1#comment:2 x].
func TestHalfConvertedTicketReferencesOnRerun(t *testing.T) {
	const raw = "[ticket:1#comment:2 x] ticket:1#comment:2 ticket:1#a [ticket:1?b=1 y]"
	const half = "[#1#comment:2 x] #1#comment:2 #1#a [#1?b=1 y]"
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg := targetFixture(t, fake.mux())
	cfg.References.Enabled, cfg.GitLab.ProjectPath = true, "g/p"
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
		"Attributes":{"summary":"T","description":"`+raw+`"},"Comments":[{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":"`+raw+`"}]}`)
	run := func() {
		t.Helper()
		if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("issues: %+v, %v", res, err)
		}
		if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("notes: %+v, %v", res, err)
		}
	}
	run()
	description, note := fake.issue["description"].(string), fake.notes[0].Body
	target := "(" + cfg.GitLab.BaseURL + "/g/p/-/issues/1)"
	want := "[x]" + target + " [comment 2 of #1]" + target + " [#1#a]" + target + " [y]" + target
	if !strings.HasPrefix(description, want) || !strings.HasPrefix(note, want) {
		t.Fatalf("description %q, note %q, want %q", description, note, want)
	}
	fake.issue["description"] = strings.Replace(description, want, half, 1)
	fake.notes[0].Body = strings.Replace(note, want, half, 1)
	puts := fake.notePuts
	for range 2 {
		run()
		if fake.issue["description"] != description || len(fake.notes) != 1 || fake.notes[0].Body != note || fake.notePuts != puts+1 {
			t.Fatalf("description %q, notes %+v after %d updates", fake.issue["description"], fake.notes, fake.notePuts-puts)
		}
	}
}
