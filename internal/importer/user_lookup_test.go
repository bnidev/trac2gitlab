package importer

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

const (
	bobMapped     = "users:\n  bob:\n    trac_username: bob\n    gitlab: bob.gl\n"
	bobUnresolved = "users:\n  bob:\n    trac_username: bob\n    action: unresolved\n"
	bobFooter     = "\n\n---\n_Originally by bob at 2020-01-03T00:00:00Z_"
)

// lookupFault makes GitLab answer the lookups of members, or of users, with an
// error. It counts these lookups and the write requests.
type lookupFault struct {
	path            string // "" for no fault
	status          int
	lookups, writes int
}

const (
	membersPath = "/api/v4/projects/1/members/all"
	usersPath   = "/api/v4/users"
)

func userLookupFixture(t *testing.T, fake *fakeTarget, fault *lookupFault) (*gitlab.Client, *config.Config) {
	t.Helper()
	fake.milestoneState = "active"
	if fake.users == nil {
		fake.users = map[string]int64{"bob.gl": 5}
	}
	answers := fake.mux()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			fault.writes++
		}
		if r.URL.Path == fault.path {
			fault.lookups++
			http.Error(w, `{"message":"no access today"}`, fault.status)
			return
		}
		answers.ServeHTTP(w, r)
	})
	client, cfg := targetFixture(t, mux)
	cfg.ImportOptions.ImportAttachments = true
	writeFixture(t, cfg.ImportOptions.UsersFile, bobMapped)
	dir := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
	writeFixture(t, filepath.Join(dir, "attachments", "1", "a.txt"), "a")
	writeFixture(t, filepath.Join(dir, "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
		"Attributes":{"summary":"T","description":"text","reporter":"bob"},"Attachments":[{"Filename":"a.txt"}],"Comments":[
		{"Time":"2020-01-03T00:00:00Z","Author":"bob","Field":"comment","OldValue":"1","NewValue":"hello attachment:a.txt"}]}`)
	return client, cfg
}

const bobText = "hello [a.txt](/uploads/1/file)"

// A lookup that fails says nothing about the user. Nothing is written with a
// wrong footer, the run reports it, and the next run does the work.
func TestFailedUserLookupIsNotAMissingUser(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		status     int
		dryRun     bool
	}{
		{"members forbidden", membersPath, http.StatusForbidden, false},
		{"members forbidden, dry-run", membersPath, http.StatusForbidden, true},
		{"members not found", membersPath, http.StatusNotFound, false},
		{"users forbidden", usersPath, http.StatusForbidden, false},
		{"users forbidden, dry-run", usersPath, http.StatusForbidden, true},
		{"users not found", usersPath, http.StatusNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, fault := &fakeTarget{}, &lookupFault{path: tc.path, status: tc.status}
			client, cfg := userLookupFixture(t, fake, fault)
			cfg.DryRun = tc.dryRun
			phases := map[string]func(*gitlab.Client, *config.Config) (Result, error){"issues": ImportIssues, "notes": ImportNotes}
			for name, phase := range phases {
				res, err := phase(client, cfg)
				if err != nil || res.Failed != 1 || res.Completed != 0 || fault.writes != 0 {
					t.Fatalf("%s: %+v, %v, %d writes; want one failure and no writes", name, res, err, fault.writes)
				}
				for _, want := range []string{`"bob.gl"`, `"bob"`, fmt.Sprint(tc.status)} {
					if !strings.Contains(res.Errors[0], want) {
						t.Errorf("%s: error %q does not name %s", name, res.Errors[0], want)
					}
				}
			}

			fault.path, cfg.DryRun = "", false
			for _, phase := range []func(*gitlab.Client, *config.Config) (Result, error){ImportIssues, ImportNotes} {
				if res, err := phase(client, cfg); err != nil || res.Failed != 0 || res.Completed != 1 {
					t.Fatalf("next run: %+v, %v", res, err)
				}
			}
			if fake.issue["description"] != "text" || len(fake.notes) != 1 || fake.notes[0].Body != bobText {
				t.Fatalf("next run: description %q, notes %+v", fake.issue["description"], fake.notes)
			}
		})
	}
}

// The next phase asks again, but one phase does not ask for every comment.
func TestFailedUserLookupIsNotRepeated(t *testing.T) {
	for _, path := range []string{membersPath, usersPath} {
		fake, fault := &fakeTarget{}, &lookupFault{path: path, status: http.StatusForbidden}
		client, cfg := userLookupFixture(t, fake, fault)
		comment := `{"Time":"2020-01-03T00:00:00Z","Author":"bob","Field":"comment","NewValue":"hello"}`
		writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), `{"ID":1,"Comments":[`+comment+strings.Repeat(","+comment, 9)+`]}`)
		for run := 1; run <= 2; run++ {
			if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 10 {
				t.Fatalf("%+v, %v", res, err)
			}
			if fault.lookups != run {
				t.Fatalf("%s: %d lookups after %d runs", path, fault.lookups, run)
			}
		}
	}
}

// An owner to assign is looked up too, for a new and for an existing issue.
func TestFailedOwnerLookup(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, dryRun := range []bool{false, true} {
			fake, fault := &fakeTarget{canRead: map[int64]bool{5: true}}, &lookupFault{path: usersPath, status: http.StatusForbidden}
			if existing {
				fake.issue = map[string]any{"id": 9, "iid": 1, "title": "old", "description": "text", "state": "opened"}
			}
			client, cfg := userLookupFixture(t, fake, fault)
			cfg.ImportOptions.AssignOwners, cfg.DryRun = true, dryRun
			writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
				`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z","Attributes":{"summary":"T","description":"text","owner":"bob"}}`)
			res, err := ImportIssues(client, cfg)
			if err != nil || res.Failed != 1 || fault.writes != 0 || !strings.Contains(res.Errors[0], "owner of issue 1: ") {
				t.Fatalf("existing=%v dry-run=%v: %+v, %v, %d writes", existing, dryRun, res, err, fault.writes)
			}
			fault.path, cfg.DryRun = "", false
			importOnce(t, client, cfg)
			if assigneeID(fake) != 5 || fake.issue["description"] != "text" {
				t.Fatalf("existing=%v: next run left %+v", existing, fake.issue)
			}
		}
	}
}

// Without a user in GitLab the comment keeps its footer, and that is no failure.
func TestAuthorWithoutGitLabUserGetsAFooter(t *testing.T) {
	for name, mapping := range map[string]string{
		"unresolved":         bobUnresolved,
		"not in GitLab":      strings.ReplaceAll(bobMapped, "bob.gl", "nobody"),
		"not in the mapping": strings.ReplaceAll(bobUnresolved, "bob", "carl"),
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeTarget{}
			client, cfg := userLookupFixture(t, fake, &lookupFault{})
			writeFixture(t, cfg.ImportOptions.UsersFile, mapping)
			for range 2 {
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || res.Completed != 1 {
					t.Fatalf("%+v, %v", res, err)
				}
				if len(fake.notes) != 1 || fake.notes[0].Body != bobText+bobFooter || fake.notePuts != 0 {
					t.Fatalf("notes %+v after %d updates", fake.notes, fake.notePuts)
				}
			}
		})
	}
}

// A comment has a footer from a run in which its author was not mapped, or in
// which an older version could not look them up. A rerun takes the footer out,
// but only from a note that is otherwise as imported.
func TestRerunRemovesFooterOfMappedAuthor(t *testing.T) {
	for _, tc := range []struct {
		name, note, want string
		puts             int
		recorded         int64 // author ID in data/trac-notes.json
	}{
		{"as imported", bobText + bobFooter, bobText, 1, 5},
		{"references still text", "hello attachment:a.txt" + bobFooter, bobText, 1, 5},
		{"footer already removed", bobText, bobText, 0, 5},
		{"text edited", "bye" + bobFooter, "bye" + bobFooter, 0, 0},
		{"footer edited", bobText + bobFooter + " and me", bobText + bobFooter + " and me", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, fault := &fakeTarget{}, &lookupFault{status: http.StatusForbidden}
			client, cfg := userLookupFixture(t, fake, fault)
			writeFixture(t, cfg.ImportOptions.UsersFile, bobUnresolved)
			run := func(failed int) {
				t.Helper()
				if res, err := ImportNotes(client, cfg); err != nil || res.Failed != failed {
					t.Fatalf("%+v, %v; want %d failed", res, err, failed)
				}
			}
			check := func(note string, puts int, author int64) {
				t.Helper()
				mapping, err := loadNoteMapping(filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json"))
				if err != nil {
					t.Fatal(err)
				}
				if len(fake.notes) != 1 || fake.notes[0].Body != note || fake.notePuts != puts {
					t.Fatalf("notes %+v after %d updates, want %q after %d", fake.notes, fake.notePuts, note, puts)
				}
				if len(mapping.Notes) != 1 || mapping.Notes[0].AuthorID != author {
					t.Fatalf("records %+v, want author %d", mapping.Notes, author)
				}
			}
			run(0)
			check(bobText+bobFooter, 0, 0)

			fake.notes[0].Body = tc.note
			writeFixture(t, cfg.ImportOptions.UsersFile, bobMapped)
			cfg.DryRun = true
			run(0)
			check(tc.note, 0, 0)
			cfg.DryRun, fault.path = false, usersPath
			run(1)
			check(tc.note, 0, 0)
			fault.path = ""
			run(0)
			run(0)
			check(tc.want, tc.puts, tc.recorded)
		})
	}
}

// A note that was never recorded, because GitLab's answer was lost, is taken
// over without the footer of the older run.
func TestUnrecordedNoteLosesFooterOfMappedAuthor(t *testing.T) {
	fake := &fakeTarget{}
	client, cfg := userLookupFixture(t, fake, &lookupFault{})
	writeFixture(t, cfg.ImportOptions.UsersFile, bobUnresolved)
	fake.loseAnswer = true
	if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 1 || fake.notes[0].Body != bobText+bobFooter {
		t.Fatalf("%+v, %v, notes %+v", res, err, fake.notes)
	}
	writeFixture(t, cfg.ImportOptions.UsersFile, bobMapped)
	if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
	if len(fake.notes) != 1 || fake.notes[0].Body != bobText {
		t.Fatalf("notes %+v", fake.notes)
	}
}

// A patch script without the authors GitLab did not answer for looks complete.
func TestAuthorPatchFailsWithTheUserLookup(t *testing.T) {
	fake, fault := &fakeTarget{}, &lookupFault{path: usersPath, status: http.StatusForbidden}
	client, cfg := userLookupFixture(t, fake, fault)
	if rows, unresolved, err := BuildAuthorPatch(cfg, client); err == nil || !strings.Contains(err.Error(), "no access today") {
		t.Fatalf("rows %+v, unresolved %v, error %v", rows, unresolved, err)
	}
	fault.path = ""
	if rows, unresolved, err := BuildAuthorPatch(cfg, client); err != nil || len(rows) != 1 || len(unresolved) != 0 {
		t.Fatalf("rows %+v, unresolved %v, error %v", rows, unresolved, err)
	}
	writeFixture(t, cfg.ImportOptions.UsersFile, bobUnresolved)
	if rows, unresolved, err := BuildAuthorPatch(cfg, client); err != nil || len(rows) != 0 || len(unresolved) != 1 {
		t.Fatalf("rows %+v, unresolved %v, error %v", rows, unresolved, err)
	}
}
