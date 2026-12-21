package validate

import (
	"strings"
	"testing"
	"time"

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
