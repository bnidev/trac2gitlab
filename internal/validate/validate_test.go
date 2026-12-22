package validate

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestCheckNotesCountsWhatIsImported(t *testing.T) {
	str := func(s string) *string { return &s }
	at := time.Date(2022, 11, 22, 16, 37, 2, 0, time.UTC)
	tickets := []importer.IssueRaw{{
		Comments: []trac.ChangeLogEntry{
			{Time: at, OldValue: str("1"), NewValue: str("a real comment")}, // counted
			{Time: at, OldValue: str("2")},                                  // marker, no text
			{Time: at, NewValue: str("In [changeset:abc123] by x")},         // changeset without a commit
			{OldValue: str("3"), NewValue: str("no time")},                  // zero time
		},
	}}
	cfg := &config.Config{}
	cfg.ExportOptions.ExportDir, cfg.ImportOptions.ImportNotes, cfg.References.Enabled = t.TempDir(), true, true
	report := &Report{}
	checkNotes(report, nil, cfg, 1, "", tickets)
	const leftOut = "1 changeset comment not imported: no Git commit in the mapping"
	if report.Notes.Expected != 1 || report.LeftOut != leftOut || !slices.Equal(report.Warnings, []string{leftOut}) {
		t.Fatalf("%+v", report)
	}
}

func TestVerdict(t *testing.T) {
	r := &Report{}
	if r.Verdict() != "PASS" {
		t.Fatalf("empty verdict = %s", r.Verdict())
	}
	r.warn("drift")
	if r.Verdict() != "PASS WITH WARNINGS" {
		t.Fatalf("warning verdict = %s", r.Verdict())
	}
	r.fail("missing")
	if r.Verdict() != "FAIL" {
		t.Fatalf("error verdict = %s", r.Verdict())
	}
}

func TestMarkdown(t *testing.T) {
	r := &Report{Issues: Section{Expected: 2, Found: 2, Matched: 2}}
	md := r.Markdown("proj")
	if !strings.Contains(md, "# Validation — proj") || !strings.Contains(md, "STATUS: PASS") {
		t.Fatalf("markdown = %s", md)
	}
}

func TestCloseEnough(t *testing.T) {
	want := time.Date(2022, 11, 22, 16, 0, 0, 0, time.UTC)
	got := want.Add(time.Second)
	if !closeEnough(&got, want) {
		t.Fatal("1s should be within tolerance")
	}
	got = want.Add(5 * time.Second)
	if closeEnough(&got, want) {
		t.Fatal("5s should be outside tolerance")
	}
	if closeEnough(nil, want) {
		t.Fatal("nil should not match")
	}
}

func TestLinkPresent(t *testing.T) {
	record := attachmentRecord{URL: "/uploads/a.png", Markdown: "![a](/uploads/a.png)"}
	if !linkPresent("see ![a](/uploads/a.png)", record) {
		t.Fatal("markdown link should match")
	}
	if !linkPresent("see /uploads/a.png", record) {
		t.Fatal("url should match")
	}
	if linkPresent("nothing", record) {
		t.Fatal("absent link should not match")
	}
}

func TestCheckIssueTimestampsClosedAt(t *testing.T) {
	str := func(s string) *string { return &s }
	closed := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	changed := time.Date(2021, 6, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		changes  []trac.ChangeLogEntry
		closedAt time.Time
		warns    bool
	}{
		{"close date matches the status change", []trac.ChangeLogEntry{{Time: closed, Field: "status", NewValue: str("closed")}}, closed, false},
		{"last change is not the close date", []trac.ChangeLogEntry{{Time: closed, Field: "status", NewValue: str("closed")}}, changed, true},
		{"older export falls back to the last change", nil, changed, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ticket := importer.IssueRaw{ID: 1, TimeCreated: closed.Format(time.RFC3339), TimeChanged: changed.Format(time.RFC3339), StatusChanges: tt.changes}
			ticket.Attributes.Status = "closed"
			report := &Report{}
			checkIssueTimestamps(report, &gitlab.Issue{State: "closed", CreatedAt: &closed, ClosedAt: &tt.closedAt}, ticket)
			if got := len(report.Warnings) > 0; got != tt.warns {
				t.Fatalf("warnings = %v", report.Warnings)
			}
		})
	}
}

func TestMarkdownListsConversionWarnings(t *testing.T) {
	summary := exporter.Summarize([]trac.ConversionWarning{
		{Ticket: 3, Field: trac.FieldComment, Comment: "2", Message: "block kept"},
		{Page: "Start", Version: 2, Field: trac.FieldPage, Message: "anchor dropped"},
	})
	tests := []struct {
		name    string
		report  *Report
		verdict string
		want    []string
		absent  []string
	}{
		{
			name:    "warnings grouped by ticket and page",
			report:  &Report{Conversion: &summary},
			verdict: "PASS WITH WARNINGS",
			want: []string{
				"## Conversion warnings",
				"2 conversion warnings in 1 ticket and 1 wiki page",
				"### ticket #3\n\n- ⚠ comment 2: block kept\n",
				"### wiki page Start\n\n- ⚠ page: anchor dropped\n",
			},
		},
		{
			name:    "no warnings",
			report:  &Report{Conversion: &exporter.ConversionSummary{}},
			verdict: "PASS",
			absent:  []string{"## Conversion warnings"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			md := tt.report.Markdown("proj")
			if got := tt.report.Verdict(); got != tt.verdict {
				t.Errorf("verdict = %s, want %s", got, tt.verdict)
			}
			for _, s := range tt.want {
				if !strings.Contains(md, s) {
					t.Errorf("markdown lacks %q:\n%s", s, md)
				}
			}
			for _, s := range tt.absent {
				if strings.Contains(md, s) {
					t.Errorf("markdown has %q:\n%s", s, md)
				}
			}
		})
	}
}

func TestLoadConversion(t *testing.T) {
	cfg := &config.Config{}
	cfg.ExportOptions.ExportDir = t.TempDir()

	r := &Report{}
	if err := loadConversion(r, cfg); err != nil {
		t.Fatal(err)
	}
	if r.Conversion != nil || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "rerun the export") {
		t.Errorf("missing file: conversion=%v warnings=%v", r.Conversion, r.Warnings)
	}

	// Kept references are listed without the file too.
	ticket := filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json")
	if err := os.MkdirAll(filepath.Dir(ticket), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ticket, []byte(`{"ID":1,"Attributes":{"description":"[[Image(gone.png)]]"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r = &Report{}
	if err := loadConversion(r, cfg); err != nil {
		t.Fatal(err)
	}
	if r.Conversion == nil || r.Conversion.Warnings != 1 || len(r.Warnings) != 1 {
		t.Errorf("missing file, kept reference: conversion=%+v warnings=%v", r.Conversion, r.Warnings)
	}

	var c exporter.ConversionWarnings
	c.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: "m"})
	if _, err := c.Write(cfg.ExportOptions.ExportDir); err != nil {
		t.Fatal(err)
	}
	r = &Report{}
	if err := loadConversion(r, cfg); err != nil {
		t.Fatal(err)
	}
	if r.Conversion == nil || r.Conversion.Warnings != 2 || len(r.Warnings) != 0 {
		t.Errorf("with file: conversion=%+v warnings=%v", r.Conversion, r.Warnings)
	}

	// Excluded wiki pages are not imported, so their warnings are not listed.
	c.Add(trac.ConversionWarning{Page: "TracGuide", Version: 1, Field: trac.FieldPage, Message: "m"})
	if _, err := c.Write(cfg.ExportOptions.ExportDir); err != nil {
		t.Fatal(err)
	}
	for want, exclude := range map[int][]string{3: nil, 2: {"Trac*"}} {
		cfg.ExportOptions.WikiExclude = exclude
		r = &Report{}
		if err := loadConversion(r, cfg); err != nil {
			t.Fatal(err)
		}
		if r.Conversion == nil || r.Conversion.Warnings != want {
			t.Errorf("excluding %q: conversion=%+v, want %d warnings", exclude, r.Conversion, want)
		}
	}
}

func TestCheckIssueOwner(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":5,"username":"bob.gl"}]`)) // the project members
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	users, err := identity.Parse([]byte("users:\n  bob:\n    trac_username: bob\n    gitlab: bob.gl\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, owner, description string
		assignee                 int64
		assign                   bool
		want                     string
	}{
		{"assigned", "bob", "text", 5, true, ""},
		{"unmapped, named", "dora", "text\n\n---\n_Originally owned by dora_", 0, true, ""},
		{"no owner", "< default >", "text", 0, true, ""},
		{"mapped, only named", "bob", "text\n\n---\n_Originally owned by bob_", 0, true, "not assigned to the Trac owner bob"},
		{"off: mapped, only named", "bob", "text\n\n---\n_Originally owned by bob_", 0, false, ""},
		{"off: assigned in GitLab", "bob", "text", 5, false, ""},
		{"off: mapped, lost", "bob", "text", 0, false, "does not keep the Trac owner bob"},
		{"mapped, lost", "bob", "text", 8, true, "does not keep the Trac owner bob"},
		{"unmapped, lost", "dora", "text", 0, true, "does not keep the Trac owner dora"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticket := importer.IssueRaw{ID: 1}
			ticket.Attributes.Owner = tc.owner
			issue := &gitlab.Issue{Description: tc.description}
			if tc.assignee != 0 {
				issue.Assignees = []*gitlab.IssueAssignee{{ID: tc.assignee}}
			}
			report := &Report{}
			checkIssueOwner(report, users, identity.NewResolver(client, 5), issue, ticket, tc.assign)
			if got := strings.Join(report.Warnings, "\n"); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
				t.Fatalf("warnings %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunIncompleteExport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `[]`
		switch r.URL.Path {
		case "/api/v4/projects/1":
			body = `{"id":1,"path_with_namespace":"g/p"}`
		case "/api/v4/projects/1/issues/1":
			body = `{"id":1,"iid":1,"state":"opened","created_at":"2022-01-01T10:00:00Z"}`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name      string
		record    *state.Export // nil: exported before exports were recorded
		noTickets bool
		verdict   string
		want      string // in the report
	}{
		{name: "no record", verdict: "PASS"},
		{name: "completed", record: &state.Export{Status: state.StatusCompleted}, verdict: "PASS"},
		{
			name:    "left out a wiki page that is included again",
			record:  &state.Export{Status: state.StatusCompleted, WikiExcluded: []state.ExcludedPage{{Name: "Guide", Author: "trac"}}},
			verdict: "PASS WITH WARNINGS",
			want:    "no longer excluded (1): Guide.",
		},
		{
			name:    "failed",
			record:  &state.Export{Status: state.StatusFailed, Error: "export tickets: 1 not exported: ticket #9\nexport wiki: boom"},
			verdict: "FAIL",
			want:    "export tickets: 1 not exported: ticket #9; export wiki: boom\n",
		},
		{name: "interrupted", record: &state.Export{Status: state.StatusRunning}, verdict: "FAIL", want: "the export was interrupted"},
		{
			name:      "failed before the first ticket",
			record:    &state.Export{Status: state.StatusFailed, Error: "failed to get ticket IDs"},
			noTickets: true,
			verdict:   "FAIL",
			want:      "failed to get ticket IDs",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := &config.Config{ProjectDir: dir}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
			cfg.ExportOptions.ExportDir = filepath.Join(dir, "data")
			if err := os.MkdirAll(filepath.Join(dir, "data", "wiki"), 0o755); err != nil {
				t.Fatal(err)
			}
			if !tt.noTickets {
				if err := os.MkdirAll(filepath.Join(dir, "data", "tickets"), 0o755); err != nil {
					t.Fatal(err)
				}
				ticket := `{"ID":1,"TimeCreated":"2022-01-01T10:00:00Z","Attributes":{"status":"new"}}`
				if err := os.WriteFile(filepath.Join(dir, "data", "tickets", "ticket-1.json"), []byte(ticket), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var none exporter.ConversionWarnings
			if _, err := none.Write(cfg.ExportOptions.ExportDir); err != nil {
				t.Fatal(err)
			}
			if tt.record != nil {
				if err := state.SaveExport(dir, *tt.record); err != nil {
					t.Fatal(err)
				}
			}
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report, err := Run(client, cfg)
			if err != nil {
				t.Fatal(err)
			}
			md := report.Markdown("proj")
			if report.Verdict() != tt.verdict || !strings.Contains(md, tt.want) {
				t.Errorf("verdict = %s, want %s with %q:\n%s", report.Verdict(), tt.verdict, tt.want, md)
			}
			// Passed or failed, the saved result names the project it checked.
			if _, err := report.Save(dir); err != nil {
				t.Fatal(err)
			}
			want := state.Target{Key: "1", URL: srv.URL, ID: 1, Path: "g/p"}
			if v := state.LoadValidation(dir); v == nil || v.Target == nil || *v.Target != want || v.StartedAt.IsZero() {
				t.Errorf("recorded %+v, want target %+v", v, want)
			}
			if line := "GitLab project: g/p on " + srv.URL + "\n"; !strings.Contains(md, line) {
				t.Errorf("report lacks %q:\n%s", line, md)
			}
		})
	}
}

func TestCheckWikiAttachments(t *testing.T) {
	const linked = "text ![a.png](uploads/h/a.png)"
	page := func(slug, content string) []*gitlab.Wiki {
		return []*gitlab.Wiki{{Slug: slug, Content: content}}
	}
	tests := []struct {
		name           string
		page           string // Trac name
		author         string
		notExported    bool
		exclude        []string
		excludeAuthors []string
		wikis          []*gitlab.Wiki
		want           Section
		warns          bool
	}{
		{name: "plain", page: "Start", wikis: page("Start", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "one space", page: "My Page", wikis: page("My-Page", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "several spaces", page: "My  Long Page", wikis: page("My-Long-Page", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "folder", page: "Parent/My Page", wikis: page("Parent/My-Page", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "umlauts", page: "Über uns Ä", wikis: page("Über-uns-Ä", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "other case", page: "My PAGE", wikis: page("my-page", linked), want: Section{Expected: 1, Found: 1, Matched: 1}},
		{name: "page missing", page: "My Page", wikis: page("Parent/My-Page", linked), want: Section{Expected: 1, Found: 1}, warns: true},
		{name: "not linked", page: "My Page", wikis: page("My-Page", "text a.png"), want: Section{Expected: 1, Found: 1}, warns: true},
		{name: "excluded by name", page: "My Page", exclude: []string{"My*"}},
		{name: "excluded by name, not exported", page: "My Page", notExported: true, exclude: []string{"My*"}},
		{name: "excluded by author", page: "My Page", author: "trac", excludeAuthors: []string{"trac"}},
		{name: "excluded, still in GitLab", page: "My Page", exclude: []string{"My*"}, wikis: page("My-Page", linked)},
		{name: "other page excluded", page: "My Page", exclude: []string{"Trac*"}, want: Section{Expected: 1, Found: 1}, warns: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(tt.wikis)
			}))
			t.Cleanup(srv.Close)

			dir := t.TempDir()
			write := func(name string, value any) {
				t.Helper()
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(dir, "wiki"), 0o755); err != nil {
				t.Fatal(err)
			}
			filename := tt.page + "/a.png"
			if !tt.notExported {
				write("wiki/page.v1.json", trac.WikiPage{
					Name: tt.page, Author: tt.author, Version: 1,
					Attachments: []trac.Attachment{{Filename: filename}},
				})
			}
			write("trac-wiki-attachments.json", attachmentMap{Attachments: []attachmentRecord{{
				Page: tt.page, Filename: filename, URL: "uploads/h/a.png", Markdown: "![a.png](uploads/h/a.png)", Target: "t",
			}}})

			cfg := &config.Config{}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			cfg.ExportOptions.ExportDir = dir
			cfg.ExportOptions.WikiExclude, cfg.ExportOptions.WikiExcludeAuthors = tt.exclude, tt.excludeAuthors
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			checkAttachments(report, client, cfg, 1, "t", nil, nil)
			if len(report.Errors) > 0 || !reflect.DeepEqual(report.Attachments, tt.want) || (len(report.Warnings) > 0) != tt.warns {
				t.Errorf("attachments = %+v, want %+v; warnings = %v, want any: %v; errors = %v",
					report.Attachments, tt.want, report.Warnings, tt.warns, report.Errors)
			}
		})
	}
}

func TestCheckWikiPages(t *testing.T) {
	const ann, bob = "text\n\n---\n_Originally by ann (Trac version 1)_\n", "text\n\n---\n_Originally by bob (Trac version 1)_\n"
	const record = `{"pages":[{"page":"My-Page","slug":"My-Page","target":"1"}]}`
	for _, tt := range []struct {
		name    string
		pages   map[string]string // page to author
		exclude []string
		wikis   []*gitlab.Wiki
		record  string
		failed  int
		errors  []string
	}{
		{name: "found", pages: map[string]string{"My Page": "ann"}, wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: ann}}},
		{name: "edited in GitLab", pages: map[string]string{"My Page": "ann"}, wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: "new"}}},
		{name: "missing", pages: map[string]string{"My Page": "ann"}, failed: 1, errors: []string{`"My Page" not found`}},
		{name: "excluded", pages: map[string]string{"My Page": "ann"}, exclude: []string{"My*"}},
		{name: "overwritten, footer tells", pages: map[string]string{"My Page": "ann", "My-Page": "bob"},
			wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: bob}}, failed: 1, errors: []string{`"My Page" not found`}},
		{name: "overwritten, same footer", pages: map[string]string{"My Page": "ann", "My-Page": "ann"},
			wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: ann}}, failed: 2, errors: []string{`"My Page" may be missing`, `"My-Page" may be missing`}},
		{name: "only the case differs", pages: map[string]string{"Start": "ann", "start": "ann"},
			wikis: []*gitlab.Wiki{{Slug: "Start", Content: ann}}, failed: 1, errors: []string{`"start" not found`}},
		{name: "imported page excluded later", pages: map[string]string{"My Page": "ann", "My-Page": "ann"}, exclude: []string{"My-Page"}, record: record,
			wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: ann}}, failed: 1, errors: []string{`"My Page" not found`}},
		{name: "other page excluded", pages: map[string]string{"My Page": "ann", "My-Page": "ann"}, exclude: []string{"My Page"}, record: record,
			wikis: []*gitlab.Wiki{{Slug: "My-Page", Content: ann}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(append([]*gitlab.Wiki{}, tt.wikis...))
			}))
			t.Cleanup(srv.Close)
			dir := t.TempDir()
			cfg := &config.Config{}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			cfg.ExportOptions.ExportDir, cfg.ExportOptions.WikiExclude = dir, tt.exclude
			if err := os.Mkdir(filepath.Join(dir, "wiki"), 0o755); err != nil {
				t.Fatal(err)
			}
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			i := 0
			for name, author := range tt.pages {
				i++
				write(fmt.Sprintf("wiki/%d.v1.json", i), fmt.Sprintf(`{"name":%q,"version":1,"author":%q}`, name, author))
			}
			if tt.record != "" {
				write("trac-wiki-pages.json", tt.record)
			}
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			checkWiki(report, client, cfg, 1, "1")
			got := strings.Join(report.Errors, "\n")
			if report.Wiki.Failed != tt.failed || len(report.Errors) != len(tt.errors) || report.Wiki.Matched != report.Wiki.Expected-tt.failed {
				t.Errorf("section %+v, errors %q", report.Wiki, got)
			}
			for _, want := range tt.errors {
				if !strings.Contains(got, want) {
					t.Errorf("errors %q lack %q", got, want)
				}
			}
		})
	}
}
