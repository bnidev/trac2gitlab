package validate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// A comment without a note fails the report, also when it shares ticket, time,
// author and text with one that has a note.
func TestCheckNotesNamesCommentsWithoutNote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"id":1,"created_at":"2020-01-03T00:00:00Z"},{"id":2,"created_at":"2020-01-03T00:00:00Z"}]`)
	}))
	t.Cleanup(srv.Close)
	record := func(note, number, author string) string {
		return `{"key":"k","ticket_id":1,"note_id":` + note + `,"number":"` + number + `","author":"` + author + `","created_at":"2020-01-03T00:00:00Z"}`
	}
	one, two, text := "1", "2", "same text"
	at := time.Date(2020, 1, 3, 0, 0, 0, 0, time.UTC)
	tickets := []importer.IssueRaw{{ID: 1, Comments: []trac.ChangeLogEntry{
		{Time: at, Author: "bob", OldValue: &one, NewValue: &text},
		{Time: at, Author: "bob", OldValue: &two, NewValue: &text},
	}}}
	for _, tt := range []struct {
		name          string
		records       []string
		skipNotes     bool
		found, failed int
	}{
		{name: "both imported", records: []string{record("1", "1", "bob"), record("2", "2", "bob")}, found: 2},
		{name: "imported by an older version", records: []string{record("1", "", "bob"), record("2", "", "bob")}, found: 2},
		{name: "one lost by an older version", records: []string{record("1", "", "bob")}, found: 1, failed: 1},
		{name: "one note recorded twice", records: []string{record("1", "", "bob"), record("1", "", "bob")}, found: 1, failed: 1},
		{name: "the other note is of a deleted comment", records: []string{record("1", "1", "bob"), record("2", "3", "bob")}, found: 2, failed: 1},
		{name: "none imported", failed: 2},
		{name: "notes are not imported", skipNotes: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			cfg.ExportOptions.ExportDir, cfg.ImportOptions.ImportNotes = t.TempDir(), !tt.skipNotes
			if err := os.WriteFile(filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json"), []byte(`{"notes":[`+strings.Join(tt.records, ",")+`]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			checkNotes(report, client, cfg, 1, "", tickets)
			if report.Notes.Expected != 2 || report.Notes.Found != tt.found || report.Notes.Failed != tt.failed || len(report.Errors) != tt.failed {
				t.Fatalf("%+v, errors %q; want %d found, %d failed", report.Notes, report.Errors, tt.found, tt.failed)
			}
			if tt.failed == 1 && !strings.HasPrefix(report.Errors[0], "comment 2 ") {
				t.Errorf("error %q does not name comment 2", report.Errors[0])
			}
			for _, msg := range report.Errors {
				if !strings.Contains(msg, " by bob at 2020-01-03T00:00:00Z on issue #1") {
					t.Errorf("error %q does not name the comment", msg)
				}
			}
		})
	}
}
