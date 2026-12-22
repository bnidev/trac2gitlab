package importer

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// TestWikiLinksEverywhere imports the same wiki links in a ticket
// description, a comment and a wiki page.
func TestWikiLinksEverywhere(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	mux := fake.mux()
	pages := map[string]string{}
	mux.HandleFunc("GET /api/v4/projects/1/wikis", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	})
	mux.HandleFunc("POST /api/v4/projects/1/wikis", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Title, Content string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		pages[in.Title] = in.Content
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"slug": in.Title})
	})
	client, cfg := targetFixture(t, mux)
	cfg.References.Enabled = true
	cfg.GitLab.ProjectPath = "g/p"

	text := utils.TracToMarkdown(`see [wiki:"Guide/First Steps#intro" the guide], [wiki:Start#part a], [[wiki:Start|b]], wiki:Start#part`)
	quoted, _ := json.Marshal(text)
	dir := cfg.ExportOptions.ExportDir
	writeFixture(t, filepath.Join(dir, "tickets", "ticket-1.json"), `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
		"Attributes":{"summary":"T","description":`+string(quoted)+`},
		"Comments":[{"Time":"2020-01-03T00:00:00Z","Author":"ann","Field":"comment","OldValue":"1","NewValue":`+string(quoted)+`}]}`)
	for _, name := range []string{"Start", "Guide/First Steps"} {
		meta, _ := json.Marshal(trac.WikiPage{Name: name, Version: 1})
		writeFixture(t, filepath.Join(dir, "wiki", name+".v1.json"), string(meta))
		writeFixture(t, filepath.Join(dir, "wiki", name+".v1.md"), text)
	}

	for name, run := range map[string]func() (Result, error){
		"issues": func() (Result, error) { return ImportIssues(client, cfg) },
		"wiki":   func() (Result, error) { return ImportWiki(client, cfg) },
	} {
		if res, err := run(); err != nil || res.Failed != 0 {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
	}
	if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 || len(fake.notes) != 1 {
		t.Fatalf("notes: %+v, %v", res, err)
	}

	start := cfg.GitLab.BaseURL + "/g/p/-/wikis/Start"
	want := "see [the guide](" + cfg.GitLab.BaseURL + "/g/p/-/wikis/Guide/First-Steps#intro), [a](" + start + "#part), [b](" + start + "), [Start#part](" + start + "#part)"
	for where, got := range map[string]string{
		"description": fake.issue["description"].(string),
		"comment":     fake.notes[0].Body,
		"wiki page":   pages["Start"],
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: got %q, want %q in it", where, got, want)
		}
	}
}
