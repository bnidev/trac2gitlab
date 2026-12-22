package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A second run must find nothing to do, and must not undo what people did in
// GitLab since.
func TestRerunLeavesIssueAlone(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg := targetFixture(t, fake.mux())
	ticket := filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json")
	write := func(status, changed string, files ...string) {
		t.Helper()
		var list []string
		for _, name := range files {
			list = append(list, `{"Filename":"`+name+`"}`)
			writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "attachments", "1", name), name)
		}
		writeFixture(t, ticket, `{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"`+changed+`",
			"Attributes":{"summary":" T ","status":"`+status+`","description":"see attachment:\"a.txt\"\n\n"},"Attachments":[`+strings.Join(list, ",")+`]}`)
	}
	run := func() {
		t.Helper()
		if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("issues: %+v, %v", res, err)
		}
		if res, err := ImportAttachments(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("attachments: %+v, %v", res, err)
		}
	}

	write("new", "2020-01-02T03:04:05Z", "a.txt", "b.txt")
	run()
	description, updates := fake.issue["description"].(string), fake.updates
	if !strings.Contains(description, "see [a.txt](/uploads/1/file)") || strings.Count(description, "/uploads/2/file") != 1 {
		t.Fatalf("attachments not linked: %s", description)
	}
	run()
	if fake.updates != updates {
		t.Fatalf("the second run updated the issue %d more times", fake.updates-updates)
	}

	// A new export brings one more file: it joins the section.
	write("new", "2020-01-02T03:04:05Z", "a.txt", "b.txt", "c.txt")
	run()
	description = fake.issue["description"].(string)
	if strings.Count(description, "## Attachments") != 1 || strings.Count(description, "/uploads/") != 3 {
		t.Fatalf("new attachment: %s", description)
	}

	// Closed by somebody in GitLab: stays closed, until Trac changes later.
	fake.issue["state"] = "closed"
	fake.events = []map[string]any{{"id": 1, "state": "closed", "created_at": "2024-05-01T00:00:00Z"}}
	run()
	if fake.issue["state"] != "closed" {
		t.Fatal("the rerun reopened an issue that was closed in GitLab")
	}
	write("reopened", "2025-01-01T00:00:00Z", "a.txt", "b.txt", "c.txt")
	run()
	if fake.issue["state"] != "opened" {
		t.Fatal("a later change in Trac was ignored")
	}
}

// The close date is the last change to closed, not the last change, both when
// the issue is created and when a rerun closes it.
func TestCloseDateIsTheStatusChange(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg := targetFixture(t, fake.mux())
	write := func(status, changed, statusChanges string) {
		t.Helper()
		writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
			`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"`+changed+`",
			"Attributes":{"summary":"T","status":"`+status+`","description":"text"},"StatusChanges":[`+statusChanges+`]}`)
	}
	run := func(want string) {
		t.Helper()
		if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("issues: %+v, %v", res, err)
		}
		if got := fake.issue["closed_at"]; fake.issue["state"] != "closed" || got != want {
			t.Fatalf("state %v, closed_at %v; want closed at %s", fake.issue["state"], got, want)
		}
	}

	write("closed", "2021-06-01T00:00:00Z", `{"Time":"2020-05-01T00:00:00Z","Field":"status","OldValue":"new","NewValue":"closed"}`)
	run("2020-05-01T00:00:00Z")

	// Reopened and closed again in Trac after the first run.
	fake.issue["state"] = "opened"
	write("closed", "2022-02-01T00:00:00Z", `{"Time":"2020-05-01T00:00:00Z","Field":"status","OldValue":"new","NewValue":"closed"},
		{"Time":"2022-01-01T00:00:00Z","Field":"status","OldValue":"closed","NewValue":"reopened"},
		{"Time":"2022-01-15T00:00:00Z","Field":"status","OldValue":"reopened","NewValue":"closed"}`)
	run("2022-01-15T00:00:00Z")
}

func TestLongTitleIsShortened(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, cfg := targetFixture(t, fake.mux())
	long := strings.Repeat("ä", 300)
	if err := os.Remove(filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
		`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z","Attributes":{"summary":"`+long+`","description":"text"}}`)
	if ids, err := LongTitles(cfg); err != nil || len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("LongTitles = %v, %v", ids, err)
	}
	for range 2 {
		if res, err := ImportIssues(client, cfg); err != nil || res.Completed != 1 {
			t.Fatalf("%+v, %v", res, err)
		}
	}
	if title := fake.issue["title"].(string); len([]rune(title)) != 255 || !strings.HasSuffix(title, "…") {
		t.Fatalf("title = %q", title)
	}
	if d := fake.issue["description"].(string); !strings.HasPrefix(d, "**Full title:** "+long+"\n\ntext") || fake.updates != 0 {
		t.Fatalf("description = %q, updates %d", d, fake.updates)
	}
}

// Older versions put Markdown links into titles, where GitLab shows them raw.
func TestRerunTakesLinksOutOfTitle(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	fake.issue = map[string]any{"id": 9, "iid": 1, "title": "[Start](https://gl/g/p/-/wikis/Start) and #1", "state": "opened"}
	client, cfg := targetFixture(t, fake.mux())
	cfg.References.Enabled = true
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Start.v1.json"), `{"name":"Start","version":1}`)
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
		`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z","Attributes":{"summary":"wiki:Start and ticket:1"}}`)
	if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	if got, want := fake.issue["title"], "wiki:Start and #1"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
}
