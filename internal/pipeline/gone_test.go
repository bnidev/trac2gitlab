package pipeline

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/internal/validate"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

type tracPage struct {
	authors []string // one per version
	text    string
	files   []string
}

// tracWorld is a Trac whose content a test changes between exports.
type tracWorld struct {
	tickets    map[int]string // description; "broken" cannot be read
	closed     map[int]bool
	milestones []string
	pages      map[string]tracPage
	failList   string // method that fails
}

func newTracWorld() *tracWorld {
	return &tracWorld{
		tickets:    map[int]string{1: "see #3 and [wiki:Old label]", 2: "two", 3: "three"},
		closed:     map[int]bool{},
		milestones: []string{"1.0", "2.0"},
		pages: map[string]tracPage{
			"Start":       {authors: []string{"ann"}, text: "ticket:3 and [wiki:Old label]"},
			"Old":         {authors: []string{"ann", "ann"}, text: "old", files: []string{"f.txt"}},
			"Sub/Ümlaut?": {authors: []string{"ann"}, text: "sub"},
		},
	}
}

func (w *tracWorld) config(t *testing.T) *config.Config {
	t.Helper()
	method := regexp.MustCompile(`<methodName>([^<]+)</methodName>`)
	param := regexp.MustCompile(`<(?:string|int|i4|i8)>([^<]*)</`)
	list := func(values []string) string {
		if len(values) == 0 {
			return "<array><data></data></array>"
		}
		return "<array><data><value>" + strings.Join(values, "</value><value>") + "</value></data></array>"
	}
	str := func(s string) string { return "<string>" + html.EscapeString(s) + "</string>" }
	num := func(n int) string { return fmt.Sprintf("<int>%d</int>", n) }
	const at = "<dateTime.iso8601>20200102T03:04:05</dateTime.iso8601>"
	member := func(name, value string) string {
		return "<member><name>" + name + "</name><value>" + value + "</value></member>"
	}
	files := func(prefix string, names []string) string {
		var out []string
		for _, name := range names {
			out = append(out, list([]string{str(prefix + name), str(""), num(1), at, str("ann")}))
		}
		return list(out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		name, first, second := string(method.FindSubmatch(body)[1]), "", 0
		if p := param.FindAllSubmatch(body, -1); len(p) > 0 {
			first = html.UnescapeString(string(p[0][1]))
			if len(p) > 1 {
				second, _ = strconv.Atoi(string(p[1][1]))
			}
		}
		id, _ := strconv.Atoi(first)
		page := w.pages[first]
		if name == w.failList || name == "ticket.get" && (w.tickets[id] == "" || w.tickets[id] == "broken") ||
			name == "wiki.getPageInfo" && (page.authors == nil || page.text == "broken") {
			http.Error(rw, "boom", http.StatusInternalServerError)
			return
		}
		value := list(nil)
		switch name {
		case "system.listMethods":
			value = list([]string{str("ticket.get"), str("ticket.query"), str("wiki.getPage")})
		case "system.getAPIVersion":
			value = list([]string{num(1), num(1), num(9)})
		case "ticket.query":
			var ids []string
			for _, id := range slices.Sorted(maps.Keys(w.tickets)) {
				if !w.closed[id] || !strings.Contains(first, "status!=closed") {
					ids = append(ids, num(id))
				}
			}
			value = list(ids)
		case "ticket.get":
			value = list([]string{num(id), at, at, "<struct>" + member("summary", str("T")) + member("reporter", str("ann")) +
				member("status", str("new")) + member("description", str(w.tickets[id])) + "</struct>"})
		case "ticket.changeLog":
			value = list([]string{list([]string{at, str("ann"), str("comment"), str("1"), str("a comment"), num(1)})})
		case "ticket.listAttachments":
			if id == 3 {
				value = files("", []string{"three.txt"})
			}
		case "ticket.getAttachment", "wiki.getAttachment":
			value = "<string>YWJj</string>"
		case "ticket.milestone.getAll":
			var names []string
			for _, m := range w.milestones {
				names = append(names, str(m))
			}
			value = list(names)
		case "ticket.milestone.get":
			value = "<struct>" + member("name", str(first)) + member("description", str("")) + "</struct>"
		case "wiki.getAllPages":
			var names []string
			for _, p := range slices.Sorted(maps.Keys(w.pages)) {
				names = append(names, str(p))
			}
			value = list(names)
		case "wiki.getPageInfo":
			if second == 0 {
				second = len(page.authors)
			}
			value = "<struct>" + member("name", str(first)) + member("version", num(second)) +
				member("author", str(page.authors[second-1])) + member("lastModified", at) + "</struct>"
		case "wiki.getPage":
			value = str(page.text)
		case "wiki.listAttachments":
			var names []string
			for _, f := range page.files {
				names = append(names, str(first+"/"+f))
			}
			value = list(names)
		}
		rw.Header().Set("Content-Type", "text/xml")
		_, _ = fmt.Fprintf(rw, `<?xml version="1.0"?><methodResponse><params><param><value>%s</value></param></params></methodResponse>`, value)
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{ProjectDir: t.TempDir()}
	cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
	cfg.ExportOptions.ExportDir = filepath.Join(cfg.ProjectDir, "data")
	cfg.ExportOptions.IncludeWiki, cfg.ExportOptions.IncludeAttachments, cfg.ExportOptions.IncludeClosedTickets = true, true, true
	cfg.References.Enabled = true
	return cfg
}

// used names everything the import would read: tickets, milestones and pages.
func used(t *testing.T, cfg *config.Config) string {
	t.Helper()
	tickets, err := importer.ReadTickets(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, data := range tickets {
		var ticket importer.IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			t.Fatal(err)
		}
		names = append(names, fmt.Sprintf("#%d", ticket.ID))
	}
	pages, err := importer.WikiPages(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		if !cfg.ExportOptions.WikiExcluded(name, pages[name].LatestAuthor()) {
			names = append(names, fmt.Sprintf("%s.v%d", name, pages[name].Meta.Version))
		}
	}
	return strings.Join(names, " ")
}

func TestExportLeavesOutWhatIsGoneFromTrac(t *testing.T) {
	const all = "#1 #2 #3 Old.v2 Start.v1 Sub/Ümlaut?.v1"
	remove := func(w *tracWorld, _ *config.Config) {
		delete(w.tickets, 3)
		delete(w.pages, "Old")
		w.milestones = []string{"1.0"}
	}
	tests := []struct {
		name   string
		change func(*tracWorld, *config.Config) // before the second export
		after  func(*testing.T, *config.Config) // after it
		want   string
		gone   string // part of the message, "" for no message
		doubt  string
		failed bool
	}{
		{name: "nothing changed", want: all},
		{name: "deleted", change: remove, want: "#1 #2 Start.v1 Sub/Ümlaut?.v1", gone: "tickets (1): #3; milestones (1): 2.0; wiki pages (1): Old."},
		{name: "renamed", change: func(w *tracWorld, _ *config.Config) {
			w.pages["New/Ö"], w.pages["sub/ümlaut?"] = w.pages["Old"], w.pages["Sub/Ümlaut?"]
			delete(w.pages, "Old")
			delete(w.pages, "Sub/Ümlaut?")
		}, want: "#1 #2 #3 New/Ö.v2 Start.v1 sub/ümlaut?.v1", gone: "wiki pages (2): Old, Sub/Ümlaut?."},
		{name: "deleted and created again with fewer versions", change: func(w *tracWorld, _ *config.Config) {
			w.pages["Old"] = tracPage{authors: []string{"bob"}, text: "new"}
		}, want: "#1 #2 #3 Old.v1 Start.v1 Sub/Ümlaut?.v1"},
		{name: "a ticket failed", change: func(w *tracWorld, c *config.Config) { remove(w, c); w.tickets[2] = "broken" }, want: all, failed: true},
		{name: "a page failed", change: func(w *tracWorld, c *config.Config) {
			remove(w, c)
			w.pages["Start"] = tracPage{authors: []string{"ann"}, text: "broken"}
		}, want: all, failed: true},
		{name: "the page list failed", change: func(w *tracWorld, c *config.Config) { remove(w, c); w.failList = "wiki.getAllPages" }, want: all, failed: true},
		{name: "the ticket list failed", change: func(w *tracWorld, c *config.Config) { remove(w, c); w.failList = "ticket.query" }, want: all, failed: true},
		{name: "interrupted", change: remove, after: func(t *testing.T, cfg *config.Config) {
			save(t, cfg, state.Export{Status: state.StatusRunning, StartedAt: *state.ExportStartedAt(cfg.ProjectDir)})
		}, want: all},
		{name: "a later export of an older version", change: remove, after: func(t *testing.T, cfg *config.Config) {
			save(t, cfg, state.Export{Status: state.StatusCompleted, StartedAt: state.ExportStartedAt(cfg.ProjectDir).Add(1)})
		}, want: all},
		{name: "no state", change: remove, after: func(t *testing.T, cfg *config.Config) {
			if err := os.RemoveAll(filepath.Join(cfg.ProjectDir, "state")); err != nil {
				t.Fatal(err)
			}
		}, want: all},
		{name: "corrupt index", change: remove, after: func(t *testing.T, cfg *config.Config) {
			if err := os.WriteFile(filepath.Join(cfg.ExportOptions.ExportDir, state.ExportIndexFile), []byte(`{"tickets":[1`), 0o644); err != nil {
				t.Fatal(err)
			}
		}, want: all},
		{name: "wiki turned off", change: func(w *tracWorld, c *config.Config) { remove(w, c); c.ExportOptions.IncludeWiki = false },
			want: "#1 #2 Old.v2 Start.v1 Sub/Ümlaut?.v1", gone: "tickets (1): #3; milestones (1): 2.0."},
		{name: "closed tickets turned off", change: func(w *tracWorld, c *config.Config) {
			delete(w.tickets, 3)
			w.closed[2], c.ExportOptions.IncludeClosedTickets = true, false
		}, want: "#1 #2 Old.v2 Start.v1 Sub/Ümlaut?.v1", gone: "tickets (1): #3."},
		{name: "empty lists", change: func(w *tracWorld, _ *config.Config) { w.tickets, w.pages, w.milestones = nil, nil, nil },
			want: all, doubt: "older export: tickets (3), milestones (2), wiki pages (3)."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newTracWorld()
			cfg := w.config(t)
			if err := Export(cfg, nil); err != nil {
				t.Fatal(err)
			}
			if tt.change != nil {
				tt.change(w, cfg)
			}
			var log []string
			if err := Export(cfg, &Progress{Line: func(s string) { log = append(log, s) }}); (err != nil) != tt.failed {
				t.Fatalf("export: %v", err)
			}
			if tt.after != nil {
				tt.after(t, cfg)
			}
			if got := used(t, cfg); got != tt.want {
				t.Errorf("used %s, want %s", got, tt.want)
			}
			gone, doubt, err := importer.GoneText(cfg)
			if err != nil || (gone == "") != (tt.gone == "") || !strings.Contains(gone, tt.gone) {
				t.Errorf("gone = %q, %v, want %q", gone, err, tt.gone)
			}
			if (doubt == "") != (tt.doubt == "") || !strings.Contains(doubt, tt.doubt) {
				t.Errorf("doubt = %q, want %q", doubt, tt.doubt)
			}
			if tt.after == nil && gone != "" && !slices.Contains(log, gone) {
				t.Errorf("the export log does not say it: %q", log)
			}
			for _, file := range []string{"tickets/ticket-3.json", "tickets/attachments/3/three.txt", "wiki/Old.v2.md", "milestones/milestone-2.0.json"} {
				if _, err := os.Stat(filepath.Join(cfg.ExportOptions.ExportDir, file)); err != nil {
					t.Errorf("the export must keep old files: %v", err)
				}
			}
		})
	}
}

func save(t *testing.T, cfg *config.Config, record state.Export) {
	t.Helper()
	if err := state.SaveExport(cfg.ProjectDir, record); err != nil {
		t.Fatal(err)
	}
}

// An export without the wiki leaves data/wiki as it is, so what the export
// before it found still holds.
func TestExportWithoutWikiKeepsWhatIsKnown(t *testing.T) {
	w := newTracWorld()
	cfg := w.config(t)
	export := func() {
		t.Helper()
		if err := Export(cfg, nil); err != nil {
			t.Fatal(err)
		}
	}
	export()
	delete(w.pages, "Old")
	w.pages["Start"] = tracPage{authors: []string{"ann", "trac"}, text: "x"}
	cfg.ExportOptions.WikiExcludeAuthors = []string{"trac"}
	export()
	cfg.ExportOptions.IncludeWiki = false
	export()
	export()
	if got, want := used(t, cfg), "#1 #2 #3 Sub/Ümlaut?.v1"; got != want {
		t.Errorf("used %s, want %s", got, want)
	}
	cfg.ExportOptions.WikiExcludeAuthors = nil
	if got := importer.IncludedAgainText(cfg); !strings.Contains(got, "(1): Start.") {
		t.Errorf("included again: %q", got)
	}
}

// The files of a page can be an older version by somebody else than the author
// it is excluded for.
func TestExcludedForItsLatestAuthor(t *testing.T) {
	w := newTracWorld()
	cfg := w.config(t)
	if err := Export(cfg, nil); err != nil {
		t.Fatal(err)
	}
	w.pages["Old"] = tracPage{authors: []string{"ann", "ann", "trac"}, text: "newer"}
	cfg.ExportOptions.WikiExcludeAuthors = []string{"trac"}
	if err := Export(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := used(t, cfg), "#1 #2 #3 Start.v1 Sub/Ümlaut?.v1"; got != want {
		t.Errorf("used %s, want %s", got, want)
	}
	result, err := discover.Run(cfg)
	if err != nil || result.WikiPages != 2 || result.WikiExcluded != 1 {
		t.Errorf("discover: %+v, %v", result, err)
	}
	if gone, _, _ := importer.GoneText(cfg); gone != "" {
		t.Errorf("an excluded page is not gone: %q", gone)
	}
	if got := importer.IncludedAgainText(cfg); got != "" {
		t.Errorf("still excluded: %q", got)
	}
	cfg.ExportOptions.WikiExcludeAuthors = nil
	if got := importer.IncludedAgainText(cfg); !strings.Contains(got, "(1): Old.") {
		t.Errorf("included again: %q", got)
	}
	if got, want := used(t, cfg), "#1 #2 #3 Old.v2 Start.v1 Sub/Ümlaut?.v1"; got != want {
		t.Errorf("included again: used %s, want %s", got, want)
	}
}

// gitlabWorld is a GitLab project that records every change.
type gitlabWorld struct {
	issues  map[string]map[string]any
	notes   map[string][]map[string]any
	wikis   map[string]map[string]any
	created []string // milestones
	writes  []string
}

func (g *gitlabWorld) serve(t *testing.T, cfg *config.Config) {
	t.Helper()
	g.issues, g.notes, g.wikis = map[string]map[string]any{}, map[string][]map[string]any{}, map[string]map[string]any{}
	id := 100
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id++
		in := map[string]any{}
		if strings.Contains(r.Header.Get("Content-Type"), "json") {
			_ = json.NewDecoder(r.Body).Decode(&in)
		}
		path, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4"))
		rest := strings.TrimPrefix(path, "/projects/1")
		if r.Method != http.MethodGet {
			g.writes = append(g.writes, r.Method+" "+rest)
		}
		part := strings.Split(rest, "/")
		var out any = []any{}
		switch {
		case path == "/version" || path == "/user":
			out = map[string]any{"version": "19.5.5", "id": 9, "is_admin": true}
		case path == "/users":
			out = []any{map[string]any{"id": 5, "username": "ann.gl"}}
		case rest == "":
			out = map[string]any{"id": 1, "path_with_namespace": "g/p", "created_at": "2024-01-01T00:00:00Z"}
		case rest == "/milestones" && r.Method == http.MethodPost:
			g.created = append(g.created, in["title"].(string))
			out = map[string]any{"id": id, "title": in["title"], "state": "active"}
		case rest == "/issues" && r.Method == http.MethodPost:
			iid := fmt.Sprint(in["iid"])
			in["id"], in["state"], in["author"] = id, "opened", map[string]any{"id": 9}
			delete(in, "labels")
			g.issues[iid], out = in, in
		case rest == "/issues":
			list := []any{}
			for iid, issue := range g.issues {
				issue["user_notes_count"] = len(g.notes[iid])
				list = append(list, issue)
			}
			out = list
		case len(part) == 3 && part[1] == "issues":
			issue := g.issues[part[2]]
			if issue == nil {
				http.NotFound(w, r)
				return
			}
			if in["description"] != nil {
				issue["description"] = in["description"]
			}
			out = issue
		case len(part) == 4 && part[3] == "notes" && r.Method == http.MethodPost:
			in["id"], in["author"] = id, map[string]any{"id": 9}
			g.notes[part[2]] = append(g.notes[part[2]], in)
			out = in
		case len(part) == 4 && part[3] == "notes":
			if g.issues[part[2]] == nil {
				http.NotFound(w, r)
				return
			}
			out = g.notes[part[2]]
		case rest == "/uploads":
			link := fmt.Sprintf("/uploads/%d/f", id)
			out = map[string]any{"id": id, "url": link, "markdown": "[f](" + link + ")"}
		case rest == "/wikis/attachments":
			link := fmt.Sprintf("uploads/%d/f", id)
			out = map[string]any{"link": map[string]any{"url": link, "markdown": "[f](" + link + ")"}}
		case rest == "/wikis" && r.Method == http.MethodPost:
			in["slug"] = strings.ReplaceAll(in["title"].(string), " ", "-")
			g.wikis[in["slug"].(string)], out = in, in
		case rest == "/wikis":
			out = slices.Collect(maps.Values(g.wikis))
		case strings.HasPrefix(rest, "/wikis/"):
			page := g.wikis[strings.TrimPrefix(rest, "/wikis/")]
			page["content"], out = in["content"], page
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
	cfg.ImportOptions.ImportIssues, cfg.ImportOptions.ImportNotes, cfg.ImportOptions.ImportAttachments = true, true, true
	cfg.ImportOptions.ImportMilestones, cfg.ImportOptions.ImportWiki = true, true
	cfg.ImportOptions.UsersFile = filepath.Join(cfg.ProjectDir, "users.yaml")
	if err := os.WriteFile(cfg.ImportOptions.UsersFile, []byte("users:\n  ann: {trac_username: ann, gitlab: ann.gl}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateSkipsWhatIsGone(t *testing.T) {
	for _, importedBefore := range []bool{false, true} {
		t.Run(fmt.Sprintf("imported before: %v", importedBefore), func(t *testing.T) {
			w, g := newTracWorld(), &gitlabWorld{}
			cfg := w.config(t)
			g.serve(t, cfg)
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			run := func(what string, fn func(*config.Config, *Progress) error) {
				t.Helper()
				if err := fn(cfg, nil); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			}
			migrate := func(cfg *config.Config, p *Progress) error { _, err := Migrate(cfg, p); return err }
			mapping := func(name string) string {
				data, err := os.ReadFile(filepath.Join(cfg.ExportOptions.ExportDir, name))
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}

			run("first export", Export)
			if importedBefore {
				run("first import", migrate)
				if len(g.issues) != 3 || len(g.wikis) != 3 || len(g.created) != 2 {
					t.Fatalf("first import: %+v", g)
				}
			}
			content := func() string { return fmt.Sprint(g.issues["3"]["description"], g.notes["3"], g.wikis["Old"]) }
			gone := content()
			w.milestones = []string{"1.0"}
			delete(w.tickets, 3)
			w.pages["New"] = w.pages["Old"]
			delete(w.pages, "Old")
			run("second export", Export)
			g.writes = nil
			cfg.DryRun = true
			dry, err := Migrate(cfg, nil)
			if err != nil || dry.Phases["issues"].Total != 2 || dry.Phases["notes"].Total != 2 || dry.Phases["wiki"].Total != 3 || dry.Phases["milestones"].Total != 1 || len(g.writes) > 0 {
				t.Errorf("dry-run plans %+v, %v, writes %q", dry.Phases, err, g.writes)
			}
			cfg.DryRun = false
			run("second import", migrate)

			if got := content(); got != gone {
				t.Errorf("content of an earlier import changed:\n%s\n%s", gone, got)
			}
			for _, write := range g.writes {
				if strings.HasPrefix(write, "DELETE") || strings.Contains(write, "/issues/3") || strings.HasSuffix(write, "/Old") {
					t.Errorf("wrote %q", write)
				}
			}
			if _, found := g.issues["2"]; !found || g.wikis["New"] == nil {
				t.Error("what is in Trac is missing")
			}
			if !importedBefore && (g.issues["3"] != nil || g.wikis["Old"] != nil || slices.Contains(g.created, "2.0")) {
				t.Errorf("imported what is gone: %+v", g)
			}
			// References to it are kept, as if it had never been exported.
			kept, err := importer.KeptReferences(cfg)
			if err != nil || len(kept) != 3 { // the page link of ticket 1, both links of Start
				t.Errorf("kept references: %+v, %v", kept, err)
			}
			if content := fmt.Sprint(g.wikis["Start"]["content"]); !strings.Contains(content, "ticket:3") {
				t.Errorf("Start = %q", content)
			}

			rows, _, err := importer.BuildAuthorPatch(cfg, client)
			if err != nil || len(rows) != 4 { // two issues, two notes
				t.Errorf("patch rows %+v, %v", rows, err)
			}
			if importedBefore {
				for file, entry := range map[string]string{"trac-notes.json": `"ticket_id": 3`, "trac-attachments.json": `"ticket_id": 3`, "trac-wiki-attachments.json": `"page": "Old"`, "trac-wiki-pages.json": `"page": "Old"`, "trac-milestones.json": `"name": "2.0"`} {
					if !strings.Contains(mapping(file), entry) {
						t.Errorf("%s lost %s", file, entry)
					}
				}
				delete(g.issues, "3") // the user may delete it, or leave it
			}
			report, err := validate.Run(client, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Errors) > 0 || report.Issues.Expected != 2 || report.Notes.Found != 2 || report.Attachments.Found != 1 || report.Attachments.Expected != 1 || report.Wiki.Expected != 3 {
				t.Errorf("validate: %+v", report)
			}
			if !strings.Contains(report.Markdown("p"), "## Gone from Trac") || slices.ContainsFunc(report.Warnings, func(s string) bool { return strings.Contains(s, "find them") }) {
				t.Errorf("report:\n%s", report.Markdown("p"))
			}
		})
	}
}

// A page whose name changes only in case takes the place of the old one in
// GitLab, so the import stops instead of replacing it.
func TestRenamedInCaseOnly(t *testing.T) {
	w, g := newTracWorld(), &gitlabWorld{}
	cfg := w.config(t)
	if err := Export(cfg, nil); err != nil {
		t.Fatal(err)
	}
	w.pages["OLD"] = w.pages["Old"]
	delete(w.pages, "Old")
	if err := Export(cfg, nil); err != nil {
		t.Fatal(err)
	}
	g.serve(t, cfg)
	if _, err := Migrate(cfg, nil); err != nil {
		t.Fatalf("both names are on disk, but only one is in Trac: %v", err)
	}
	if g.wikis["OLD"] == nil || g.wikis["Old"] != nil {
		t.Errorf("wikis %v", g.wikis)
	}

	w.pages["Old"] = w.pages["OLD"]
	delete(w.pages, "OLD")
	if err := Export(cfg, nil); err != nil {
		t.Fatal(err)
	}
	g.writes = nil
	if _, err := Migrate(cfg, nil); err == nil || !strings.Contains(err.Error(), `imported from the Trac page "OLD"`) || len(g.writes) > 0 {
		t.Errorf("renamed after the import: %v, writes %q", err, g.writes)
	}
}
