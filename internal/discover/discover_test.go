package discover

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tickets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "wiki"), 0755); err != nil {
		t.Fatal(err)
	}
	ticket := `{"ID":1,"Attributes":{"reporter":"jdoe","owner":"jane","description":"x","status":"closed"},"Comments":[{"Time":"2022-11-22T16:37:02Z","Author":"jdoe","Field":"comment","OldValue":"1","NewValue":"hi"}],"Attachments":[]}`
	if err := os.WriteFile(filepath.Join(dir, "tickets", "ticket-1.json"), []byte(ticket), 0644); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(trac.WikiPage{Name: "Page", Author: "jdoe", Version: 1, LastModified: time.Now()})
	if err := os.WriteFile(filepath.Join(dir, "wiki", "Page.v1.json"), meta, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wiki", "Page.v1.md"), []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{ExportOptions: config.ExportOptions{ExportDir: dir}}
	result, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Tickets != 1 || result.Comments != 1 || result.WikiPages != 1 {
		t.Fatalf("counts = %+v", result)
	}
	if len(result.Authors) != 2 {
		t.Fatalf("authors = %+v", result.Authors)
	}
	var jdoe Author
	for _, a := range result.Authors {
		if a.Name == "jdoe" {
			jdoe = a
		}
	}
	if jdoe.Tickets != 1 || jdoe.Comments != 1 || jdoe.Wiki != 1 {
		t.Fatalf("jdoe = %+v", jdoe)
	}
}

func TestRunSkipsMissingOwners(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tickets"), 0755); err != nil {
		t.Fatal(err)
	}
	for i, owner := range []string{"", "< default >", " < default > ", "jane"} {
		ticket := fmt.Sprintf(`{"ID":%d,"Attributes":{"reporter":"jdoe","owner":%q}}`, i+1, owner)
		if err := os.WriteFile(filepath.Join(dir, "tickets", fmt.Sprintf("ticket-%d.json", i+1)), []byte(ticket), 0644); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Run(&config.Config{ExportOptions: config.ExportOptions{ExportDir: dir}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Author{{Name: "jane", Owned: 1}, {Name: "jdoe", Tickets: 4}}
	if !slices.Equal(result.Authors, want) {
		t.Fatalf("authors = %+v, want %+v", result.Authors, want)
	}
}

func TestWriteUsers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mappings", "users.yaml")
	result := &Result{Authors: []Author{{Name: "John Doe"}}}
	if _, err := WriteUsers(path, result); err != nil {
		t.Fatalf("WriteUsers: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "action: unresolved") || !strings.Contains(string(data), "trac_username: John Doe") {
		t.Fatalf("users.yaml = %s", data)
	}
}

func TestWriteUsersAddsNewAuthors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.yaml")
	const before = "# reviewed by hand\nusers:\n    ann:\n        trac_username: Ann # left\n        gitlab: ann.smith\n        confidence: manual\n"
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	result := &Result{Authors: []Author{{Name: "ann"}, {Name: "Bob"}, {Name: "bob"}, {Name: "Ann@x.org", GitLab: "ann2", Matched: "email"}}}
	added, err := WriteUsers(path, result)
	if err != nil || len(added) != 2 {
		t.Fatalf("added %+v, %v", added, err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), before) {
		t.Fatalf("existing entries changed:\n%s", data)
	}
	mapping, err := identity.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if bob, ok := mapping.Resolve("bob"); !ok || bob.Resolved() {
		t.Fatalf("bob = %+v, %v", bob, ok)
	}
	if u, ok := mapping.Resolve("ann@x.org"); !ok || u.GitLab != "ann2" {
		t.Fatalf("email match = %+v, %v", u, ok)
	}
	if added, err := WriteUsers(path, result); err != nil || len(added) != 0 {
		t.Fatalf("second run added %+v, %v", added, err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(data) {
		t.Fatal("second run changed the file")
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"John Doe": "john-doe",
		"john.doe": "john.doe",
		"  ":       "unknown",
		"a / b":    "a-b",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func writeWikiPage(t *testing.T, dir, name, author string, attachmentAuthors ...string) {
	t.Helper()
	page := trac.WikiPage{Name: name, Author: author, Version: 1, LastModified: time.Now()}
	for _, a := range attachmentAuthors {
		page.Attachments = append(page.Attachments, trac.Attachment{Filename: "f.png", Author: a})
	}
	meta, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wiki", name+".v1.json"), meta, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wiki", name+".v1.md"), []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRunSkipsExcludedWikiPages(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"tickets", "wiki"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeWikiPage(t, dir, "TracGuide", "trac", "trac-attachment-author")
	writeWikiPage(t, dir, "TracLinks", "someone")
	writeWikiPage(t, dir, "Notes", "jdoe")

	cfg := &config.Config{ExportOptions: config.ExportOptions{
		ExportDir:          dir,
		WikiExcludeAuthors: []string{"trac"},
		WikiExclude:        []string{"TracL*"},
	}}
	result, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.WikiPages != 1 || result.WikiExcluded != 2 {
		t.Fatalf("wiki pages/excluded = %d/%d, want 1/2", result.WikiPages, result.WikiExcluded)
	}
	names := map[string]bool{}
	for _, a := range result.Authors {
		names[a.Name] = true
	}
	if len(names) != 1 || !names["jdoe"] {
		t.Fatalf("only the author of a migrated page may be discovered, got %v", names)
	}
}

func TestRunWithoutExclusionsKeepsEveryWikiAuthor(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"tickets", "wiki"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeWikiPage(t, dir, "TracGuide", "trac")
	writeWikiPage(t, dir, "Notes", "jdoe")
	result, err := Run(&config.Config{ExportOptions: config.ExportOptions{ExportDir: dir}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.WikiPages != 2 || result.WikiExcluded != 0 || len(result.Authors) != 2 {
		t.Fatalf("empty config must discover everyone, got %+v", result)
	}
}
