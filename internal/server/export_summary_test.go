package server

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/state"
)

func TestExportSummaryCountsWhatWasExported(t *testing.T) {
	srv, dir := newWikiProject(t, "")
	writeWikiVersion(t, dir, "Keep", "jdoe", "2022-01-01T10:00:00Z", 1)
	tickets := filepath.Join(dir, "data", "tickets")
	if err := os.MkdirAll(tickets, 0o755); err != nil {
		t.Fatal(err)
	}
	ticket := `{"ID":1,"Attributes":{"reporter":"jdoe","owner":"jane","description":"x","status":"closed"},"Comments":[{"Time":"2022-11-22T16:37:02Z","Author":"jdoe","Field":"comment","OldValue":"1","NewValue":"hi"}],"Attachments":[]}`
	if err := os.WriteFile(filepath.Join(tickets, "ticket-1.json"), []byte(ticket), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body["exists"] != true || body["tickets"] != float64(1) || body["comments"] != float64(1) || body["wikiPages"] != float64(1) {
		t.Errorf("summary = %v", body)
	}
}

// Trac's changeset comments are counted, and so are the authors of those that
// the import writes.
func TestExportSummaryChangesetComments(t *testing.T) {
	srv, dir := newWikiProject(t, "")
	tickets, mappings := filepath.Join(dir, "data", "tickets"), filepath.Join(dir, "mappings")
	if err := os.MkdirAll(tickets, 0o755); err != nil {
		t.Fatal(err)
	}
	comment := func(author, text string) string {
		return `{"Time":"2022-11-22T16:37:02Z","Author":"` + author + `","Field":"comment","OldValue":"1","NewValue":"` + text + `"}`
	}
	ticket := `{"ID":1,"Attributes":{},"Comments":[` + comment("ann", "hi") + "," +
		comment("bob", `In [changeset:\"aaaaaaaaaaaa/r\" a]:\n\nfix`) + "," + comment("eve", `In [changeset:\"bbbbbbbbbbbb/r\" b]:\n\nfix`) + `]}`
	if err := os.WriteFile(filepath.Join(tickets, "ticket-1.json"), []byte(ticket), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(comments, imported, leftOut float64, text, missingFile, missingDir string, authors ...string) {
		t.Helper()
		_, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
		want := map[string]any{"imported": imported, "leftOut": leftOut, "text": text, "missingFile": missingFile, "missingDir": missingDir}
		if got, _ := body["changesets"].(map[string]any); body["comments"] != comments || !maps.Equal(got, want) {
			t.Errorf("summary = %v, want %v comments and %v", body, comments, want)
		}
		cfg, err := config.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		res, err := discover.Run(&cfg)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, author := range res.Authors {
			names = append(names, author.Name)
		}
		if !slices.Equal(names, authors) {
			t.Errorf("authors = %q, want %q", names, authors)
		}
	}
	const none = "2 changeset comments not imported: no Git commit in the mapping"
	check(1, 0, 2, none, "mappings/hg-changesets.json", "mappings", "ann")
	if _, err := os.Stat(mappings); !os.IsNotExist(err) {
		t.Errorf("reading the summary must not create the folder: %v", err)
	}
	if err := os.Mkdir(mappings, 0o755); err != nil {
		t.Fatal(err)
	}
	check(1, 0, 2, none, "mappings/hg-changesets.json", "", "ann")
	if err := os.WriteFile(filepath.Join(mappings, "hg-changesets.json"), []byte(`{"changesets":{"aaaaaaaaaaaa":"1111111"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	check(2, 1, 1, "1 changeset comment not imported: no Git commit in the mapping", "", "", "ann", "bob")
}

func TestExportSummaryBeforeAnyExport(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	code, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
	if code != http.StatusOK || body["exists"] != false {
		t.Fatalf("no export must answer exists=false, got %d %v", code, body)
	}
}

func TestExportSummaryConversionWarnings(t *testing.T) {
	tests := []struct {
		name string
		file string // data/conversion-warnings.json; "" writes none
		desc string // description of ticket 1
		opts string // export_options in migration.yaml
		text string
	}{
		{name: "export before warnings were kept"},
		{name: "no warnings", file: `{"warnings": []}`, text: "No conversion warnings"},
		{
			name: "warnings",
			file: `{"warnings": [{"ticket": 1, "field": "description", "message": "m"}, {"page": "Start", "version": 2, "field": "page", "message": "m"}]}`,
			text: "2 conversion warnings in 1 ticket and 1 wiki page",
		},
		{
			name: "excluded wiki page",
			file: `{"warnings": [{"ticket": 1, "field": "description", "message": "m"}, {"page": "Start", "version": 2, "field": "page", "message": "m"}]}`,
			opts: "export_options:\n  wiki_exclude: [\"St*\"]\n",
			text: "1 conversion warning in 1 ticket",
		},
		{
			name: "kept reference",
			file: `{"warnings": []}`,
			desc: "[[Image(gone.png)]]",
			text: "1 conversion warning in 1 ticket",
		},
		{
			name: "kept reference in an old export",
			desc: "[[Image(gone.png)]]",
			text: "1 conversion warning in 1 ticket",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, dir := newWikiProject(t, tt.opts)
			if err := os.MkdirAll(filepath.Join(dir, "data", "tickets"), 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.desc != "" {
				ticket := `{"ID":1,"Attributes":{"description":"` + tt.desc + `"}}`
				if err := os.WriteFile(filepath.Join(dir, "data", "tickets", "ticket-1.json"), []byte(ticket), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tt.file != "" {
				if err := os.WriteFile(filepath.Join(dir, "data", "conversion-warnings.json"), []byte(tt.file), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
			if code != http.StatusOK {
				t.Fatalf("status %d", code)
			}
			conv, _ := body["conversion"].(map[string]any)
			if tt.text == "" {
				if body["conversion"] != nil {
					t.Errorf("conversion = %v, want null", body["conversion"])
				}
				return
			}
			if conv == nil || conv["text"] != tt.text {
				t.Errorf("conversion = %v, want text %q", conv, tt.text)
			}
			if groups, _ := conv["groups"].([]any); groups == nil {
				t.Errorf("groups must be a list, got %v", conv["groups"])
			}
		})
	}
}

// Saving the exclusions is enough to see which pages need a new export.
func TestExportSummaryPagesIncludedAgain(t *testing.T) {
	srv, dir := newWikiProject(t, "export_options:\n  wiki_exclude: [\"Guide\"]\n")
	if err := os.MkdirAll(filepath.Join(dir, "data", "tickets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := state.SaveExport(dir, state.Export{Status: state.StatusCompleted, WikiExcluded: []state.ExcludedPage{{Name: "Guide", Author: "trac"}}}); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		_, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
		if got, ok := body["includedAgain"].(string); !ok || (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("includedAgain = %v, want %q", body["includedAgain"], want)
		}
	}
	check("")
	if code, body := serve(t, srv, "PUT", "/api/wiki/exclusions?project=demo", `{"exclude":[],"excludeAuthors":[]}`); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	check("(1): Guide.")
}

func TestExportSummaryNamesWhatIsGone(t *testing.T) {
	srv, dir := newWikiProject(t, "")
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(filepath.Join(data, "tickets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2"} {
		if err := os.WriteFile(filepath.Join(data, "tickets", "ticket-"+id+".json"), []byte(`{"ID":`+id+`}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Date(2024, 1, 2, 3, 4, 5, 678, time.UTC)
	if err := state.SaveExport(dir, state.Export{Status: state.StatusCompleted, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ids         []int
		tickets     float64
		gone, doubt string
	}{
		{nil, 2, "", ""},
		{[]int{1, 2}, 2, "", ""},
		{[]int{1}, 1, "tickets (1): #2.", ""},
		{[]int{}, 2, "", "tickets (2)"},
	} {
		if err := state.SaveExportIndex(data, state.ExportIndex{ExportStartedAt: started, Tickets: tc.ids}); err != nil {
			t.Fatal(err)
		}
		_, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
		gone, _ := body["gone"].(string)
		doubt, _ := body["goneDoubt"].(string)
		if body["tickets"] != tc.tickets || (gone == "") != (tc.gone == "") || !strings.Contains(gone, tc.gone) || (doubt == "") != (tc.doubt == "") || !strings.Contains(doubt, tc.doubt) {
			t.Errorf("%v: tickets %v, gone %q, doubt %q", tc.ids, body["tickets"], gone, doubt)
		}
	}
}
