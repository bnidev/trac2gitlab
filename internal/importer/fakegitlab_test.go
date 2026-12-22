package importer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeNote struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	System    bool      `json:"system"`
	CreatedAt time.Time `json:"created_at"`
}

// fakeTarget is a GitLab project with one issue slot and one milestone. Like
// GitLab, it refuses to put an issue into a closed milestone.
type fakeTarget struct {
	notes          []fakeNote
	loseAnswer     bool // store the next note or change to one, then drop the answer
	milestoneState string
	issue          map[string]any
	uploads        int
	notePuts       int
	updates        int              // PUT requests for the issue
	events         []map[string]any // closed and reopened in GitLab
	users          map[string]int64 // GitLab usernames
	canRead        map[int64]bool   // users who can read the project
}

func (f *fakeTarget) mux() *http.ServeMux {
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	milestone := func() map[string]any {
		return map[string]any{"id": 7, "title": "Old", "state": f.milestoneState}
	}
	write := func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if id, _ := in["milestone_id"].(float64); id != 0 {
			if f.milestoneState == "closed" {
				http.Error(w, `{"message":"milestone is closed"}`, http.StatusBadRequest)
				return
			}
			f.issue["milestone"] = milestone()
		}
		if title, _ := in["title"].(string); len([]rune(title)) > 255 {
			http.Error(w, `{"message":{"title":["is too long"]}}`, http.StatusBadRequest)
			return
		}
		if f.issue["state"] == nil {
			f.issue["state"] = "opened"
		}
		for _, key := range []string{"title", "description"} {
			if in[key] != nil {
				f.issue[key] = strings.TrimSpace(in[key].(string))
			}
		}
		// GitLab answers with success and leaves out who cannot read the project.
		if ids, _ := in["assignee_ids"].([]any); len(ids) == 1 {
			id := int64(ids[0].(float64))
			if f.canRead[id] {
				f.issue["assignees"] = []any{map[string]any{"id": id}}
				for name, user := range f.users {
					if user == id {
						f.notes = append(f.notes, fakeNote{ID: 100, Body: "assigned to @" + name, System: true})
					}
				}
			}
		}
		if event := in["state_event"]; event != nil {
			f.issue["state"] = map[any]string{"close": "closed", "reopen": "opened"}[event]
			// GitLab takes closed_at from updated_at.
			if event == "close" {
				f.issue["closed_at"] = in["updated_at"]
			}
		}
		reply(w, f.issue)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": 1, "created_at": "2024-01-01T00:00:00Z"})
	})
	mux.HandleFunc("GET /api/v4/projects/1/members/all", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{}) })
	mux.HandleFunc("GET /api/v4/users", func(w http.ResponseWriter, r *http.Request) {
		found := []any{}
		if id, ok := f.users[r.URL.Query().Get("username")]; ok {
			found = append(found, map[string]any{"id": id, "username": r.URL.Query().Get("username")})
		}
		reply(w, found)
	})
	mux.HandleFunc("GET /api/v4/projects/1/milestones", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{milestone()}) })
	mux.HandleFunc("PUT /api/v4/projects/1/milestones/7", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Event string `json:"state_event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.milestoneState = map[string]string{"activate": "active", "close": "closed"}[in.Event]
		reply(w, milestone())
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, []any{map[string]any{"id": 9, "iid": 1, "user_notes_count": len(f.notes)}})
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues/1", func(w http.ResponseWriter, r *http.Request) {
		if f.issue == nil {
			http.NotFound(w, r)
			return
		}
		reply(w, f.issue)
	})
	mux.HandleFunc("POST /api/v4/projects/1/issues", func(w http.ResponseWriter, r *http.Request) {
		f.issue = map[string]any{"id": 9, "iid": 1}
		write(w, r)
		if f.issue["title"] == nil {
			f.issue = nil
		}
	})
	mux.HandleFunc("PUT /api/v4/projects/1/issues/1", func(w http.ResponseWriter, r *http.Request) {
		f.updates++
		write(w, r)
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues/1/resource_state_events", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, append([]map[string]any{}, f.events...))
	})
	mux.HandleFunc("POST /api/v4/projects/1/uploads", func(w http.ResponseWriter, _ *http.Request) {
		f.uploads++
		url := fmt.Sprintf("/uploads/%d/file", f.uploads)
		reply(w, map[string]any{"id": f.uploads, "url": url, "markdown": "[file](" + url + ")"})
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues/1/notes", func(w http.ResponseWriter, _ *http.Request) { reply(w, f.notes) })
	mux.HandleFunc("POST /api/v4/projects/1/issues/1/notes", func(w http.ResponseWriter, r *http.Request) {
		var note fakeNote
		_ = json.NewDecoder(r.Body).Decode(&note)
		note.ID = int64(len(f.notes) + 1)
		f.notes = append(f.notes, note)
		if f.loseAnswer {
			f.loseAnswer = false
			http.Error(w, "gone", http.StatusBadRequest)
			return
		}
		reply(w, note)
	})
	mux.HandleFunc("PUT /api/v4/projects/1/issues/1/notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if id < 1 || id > len(f.notes) {
			http.NotFound(w, r)
			return
		}
		note := &f.notes[id-1]
		_ = json.NewDecoder(r.Body).Decode(note)
		f.notePuts++
		if f.loseAnswer {
			f.loseAnswer = false
			http.Error(w, "gone", http.StatusBadRequest)
			return
		}
		reply(w, note)
	})
	return mux
}

func TestNoteIsNotCreatedTwice(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active", loseAnswer: true}
	client, cfg := targetFixture(t, fake.mux())
	if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 1 {
		t.Fatalf("lost answer: %+v, %v", res, err)
	}
	if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 1 {
		t.Fatalf("retry: %+v, %v", res, err)
	}
	if len(fake.notes) != 1 {
		t.Fatalf("%d notes, want 1: %+v", len(fake.notes), fake.notes)
	}

	// A new export converts the same comment differently.
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","Attributes":{},
		"Comments":[{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":"better text"}]}`)
	for range 2 {
		if res, err := ImportNotes(client, cfg); err != nil || res.Completed != 1 {
			t.Fatalf("changed text: %+v, %v", res, err)
		}
	}
	if len(fake.notes) != 1 || !strings.HasPrefix(fake.notes[0].Body, "better text") {
		t.Fatalf("note was not updated in place: %+v", fake.notes)
	}
}

func TestIssueJoinsClosedMilestone(t *testing.T) {
	for _, existing := range []bool{false, true} {
		fake := &fakeTarget{milestoneState: "closed"}
		if existing { // imported by an older version, without its milestone
			fake.issue = map[string]any{"id": 9, "iid": 1, "title": "T", "state": "opened"}
		}
		client, cfg := targetFixture(t, fake.mux())
		writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
			`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z","Attributes":{"summary":"T","milestone":"Old"}}`)

		cfg.DryRun = true
		if _, err := ImportIssues(client, cfg); err != nil || fake.milestoneState != "closed" {
			t.Fatalf("dry-run: milestone %s, %v", fake.milestoneState, err)
		}
		cfg.DryRun = false
		if res, err := ImportIssues(client, cfg); err != nil || res.Completed != 1 {
			t.Fatalf("existing=%v: %+v, %v", existing, res, err)
		}
		if fake.issue["milestone"] == nil {
			t.Fatalf("existing=%v: issue has no milestone", existing)
		}
		if fake.milestoneState != "closed" {
			t.Fatalf("existing=%v: milestone left %s", existing, fake.milestoneState)
		}
	}
}
