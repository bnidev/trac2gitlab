package validate

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestCountComments(t *testing.T) {
	str := func(s string) *string { return &s }
	at := time.Date(2022, 11, 22, 16, 37, 2, 0, time.UTC)
	tickets := []importer.IssueRaw{{
		Comments: []trac.ChangeLogEntry{
			{Time: at, OldValue: str("1"), NewValue: str("a real comment")}, // counted
			{Time: at, OldValue: str("2")},                                  // marker, no text
			{Time: at, NewValue: str("In [changeset:abc] by x")},            // changeset ref
			{OldValue: str("3"), NewValue: str("no time")},                  // zero time
		},
	}}
	if got := countComments(tickets); got != 1 {
		t.Fatalf("countComments = %d, want 1", got)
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

	var c exporter.ConversionWarnings
	c.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: "m"})
	if _, err := c.Write(cfg.ExportOptions.ExportDir); err != nil {
		t.Fatal(err)
	}
	r = &Report{}
	if err := loadConversion(r, cfg); err != nil {
		t.Fatal(err)
	}
	if r.Conversion == nil || r.Conversion.Warnings != 1 || len(r.Warnings) != 0 {
		t.Errorf("with file: conversion=%+v warnings=%v", r.Conversion, r.Warnings)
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
