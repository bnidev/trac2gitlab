package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

func targetFixture(t *testing.T, mux *http.ServeMux) (*gitlab.Client, *config.Config) {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
	dir := t.TempDir()
	cfg.ExportOptions.ExportDir = dir
	cfg.ImportOptions.UsersFile = filepath.Join(dir, "users.yaml")
	cfg.ImportOptions.ImportWiki = true
	writeFixture(t, cfg.ImportOptions.UsersFile, "users:\n  ann:\n    trac_username: ann\n    action: unresolved\n")
	writeFixture(t, filepath.Join(dir, "tickets", "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","Attributes":{},
		"Comments":[{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":"/close"}]}`)
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return client, cfg
}

func writeFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckTarget(t *testing.T) {
	const ours = `[{"id":9,"iid":1,"title":"Ours","created_at":"2020-01-02T03:04:05Z"}]`
	const foreign = `[{"id":9,"iid":1,"title":"Production","created_at":"2024-01-01T00:00:00Z"}]`
	for _, tc := range []struct {
		name, issues, wikis string
		present             int
		conflicts           []string
	}{
		{"empty project", `[]`, `[]`, 0, nil},
		{"resumed migration", ours, `[{"slug":"My-Page","content":"x\n\n---\n_Originally by ann (Trac version 1)_\n"}]`, 1, nil},
		{"issue outside the import", `[{"id":9,"iid":77,"title":"New","created_at":"2024-01-01T00:00:00Z"}]`, `[]`, 0, nil},
		{"foreign issue", foreign, `[]`, 0, []string{`issue #1 "Production"`}},
		{"foreign wiki page", `[]`, `[{"slug":"My-Page","content":"hello"}]`, 0, []string{`wiki page "My Page"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			reply := func(body string) http.HandlerFunc {
				return func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, body)
				}
			}
			mux.HandleFunc("GET /api/v4/projects/1", reply(`{"id":1}`))
			mux.HandleFunc("GET /api/v4/projects/1/issues", reply(tc.issues))
			mux.HandleFunc("GET /api/v4/projects/1/wikis", reply(tc.wikis))
			client, cfg := targetFixture(t, mux)
			wiki := filepath.Join(cfg.ExportOptions.ExportDir, "wiki")
			writeFixture(t, filepath.Join(wiki, "My Page.v1.json"), `{"name":"My Page","version":1,"author":"ann"}`)
			writeFixture(t, filepath.Join(wiki, "My Page.v1.md"), "text")

			issues, err := client.ListProjectIssues(1)
			if err != nil {
				t.Fatal(err)
			}
			present, err := CheckTarget(client, cfg, 1, issues)
			if present != tc.present || (err != nil) != (tc.conflicts != nil) {
				t.Fatalf("present=%d err=%v, want present=%d conflicts=%v", present, err, tc.present, tc.conflicts)
			}
			for _, want := range tc.conflicts {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not name %s", err, want)
				}
			}
		})
	}
}

// TestNotesFollowTheTarget switches the GitLab project between runs: the second
// project must get its own notes, and returning to the first must add none.
func TestNotesFollowTheTarget(t *testing.T) {
	created := "2024-01-01T00:00:00Z"
	var bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":1,"created_at":%q}`, created)
	})
	mux.HandleFunc("POST /api/v4/projects/1/issues/1/notes", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Body string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		bodies = append(bodies, in.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":%d}`, len(bodies))
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[]`)
	})
	client, cfg := targetFixture(t, mux)
	run := func(want int) {
		t.Helper()
		if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 1 {
			t.Fatalf("result %+v, err %v", res, err)
		}
		if len(bodies) != want {
			t.Fatalf("%d notes created, want %d", len(bodies), want)
		}
	}
	run(1)
	run(1) // resume: nothing new
	first := created
	created = "2025-01-01T00:00:00Z" // same ID, another project
	run(2)
	created = first
	run(2)
	if !strings.HasPrefix(bodies[0], `\/close`) {
		t.Fatalf("command not escaped: %q", bodies[0])
	}
}

func TestRetireUntaggedRecords(t *testing.T) {
	client, cfg := targetFixture(t, http.NewServeMux())
	_ = client
	dir := cfg.ExportOptions.ExportDir
	writeFixture(t, filepath.Join(dir, "trac-notes.json"), `{"notes":[{"key":"old","note_id":1},{"key":"new","note_id":2,"target":"1"},{"key":"swallowed","note_id":0,"target":"1"}]}`)
	writeFixture(t, filepath.Join(dir, "trac-attachments.json"), `{"attachments":[{"filename":"old"}]}`)
	writeFixture(t, filepath.Join(dir, "trac-wiki-attachments.json"), `{"attachments":[{"filename":"old"}]}`)
	if err := RetireUntaggedRecords(cfg); err != nil {
		t.Fatal(err)
	}
	notes, err := loadNoteMapping(filepath.Join(dir, "trac-notes.json"))
	if err != nil {
		t.Fatal(err)
	}
	notes.forTarget("1")
	if len(notes.Notes) != 1 || notes.Notes[0].Key != "new" || len(notes.others) != 1 {
		t.Fatalf("notes = %+v", notes)
	}
	uploads, err := loadAttachmentMapping(filepath.Join(dir, "trac-attachments.json"))
	if err != nil {
		t.Fatal(err)
	}
	wiki, err := loadWikiAttachmentMapping(filepath.Join(dir, "trac-wiki-attachments.json"))
	if err != nil {
		t.Fatal(err)
	}
	uploads.forTarget("1")
	wiki.forTarget("1")
	if len(uploads.Attachments) != 0 || len(wiki.Attachments) != 0 {
		t.Fatalf("old uploads still count: %+v %+v", uploads, wiki)
	}
}
