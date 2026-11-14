package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestExportSummaryCountsWhatWasExported(t *testing.T) {
	srv, dir := newWikiProject(t, "")
	writeWikiVersion(t, dir, "Keep", "jdoe", "2022-01-01T10:00:00Z", 1)
	tickets := filepath.Join(dir, "data", "tickets")
	if err := os.MkdirAll(tickets, 0o755); err != nil {
		t.Fatal(err)
	}
	ticket := `{"ID":1,"Attributes":{"reporter":"jdoe","owner":"jane","description":"x","status":"closed"},"Comments":[{"Time":"2022-11-22T16:37:02Z","Author":"jdoe","Field":"comment","OldValue":"hi"}],"Attachments":[]}`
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

func TestExportSummaryBeforeAnyExport(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	code, body := serve(t, srv, "GET", "/api/export/summary?project=demo", "")
	if code != http.StatusOK || body["exists"] != false {
		t.Fatalf("no export must answer exists=false, got %d %v", code, body)
	}
}
