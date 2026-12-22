package importer

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// checkFixtureTarget runs CheckTarget with the issues of the fake project.
func checkFixtureTarget(t *testing.T, client *gitlab.Client, cfg *config.Config) (int, error) {
	t.Helper()
	issues, err := client.ListProjectIssues(1)
	if err != nil {
		t.Fatal(err)
	}
	return CheckTarget(client, cfg, 1, issues)
}

func TestCheckTargetMilestones(t *testing.T) {
	const (
		target   = "1@2024-01-01T00:00:00Z"
		other    = "1@2020-01-01T00:00:00Z"
		imported = `[{"id":9,"iid":1,"title":"Ours","created_at":"2020-01-02T03:04:05Z"}]`
		trac     = `{"name":"2.0","description":"from Trac","due_date":"2020-05-01T16:00:00Z"}`
		closed   = `{"name":"2.0","description":"from Trac","completed_date":"2020-05-01T16:00:00Z"}`
		edited   = `[{"id":7,"title":"2.0","description":"pre-existing","state":"active"}]`
		executed = "status: completed\nphases:\n  milestones: {status: completed}\n"
	)
	record := func(id, target string) string {
		return `{"milestones":[{"name":"2.0","milestone_id":` + id + `,"target":"` + target + `"}]}`
	}
	for _, tc := range []struct {
		name, trac, milestones, issues, records, state string
		disabled, conflict                             bool
	}{
		{name: "none in the target", trac: trac, milestones: `[]`},
		{name: "other title", trac: trac, milestones: `[{"id":7,"title":"3.0","state":"active"}]`},
		{name: "foreign", trac: trac, milestones: edited, conflict: true},
		{name: "foreign, milestones disabled", trac: trac, milestones: edited, disabled: true},
		{name: "foreign, other due date", trac: trac, milestones: `[{"id":7,"title":"2.0","description":"from Trac","due_date":"2020-06-01","state":"active"}]`, conflict: true},
		{name: "foreign, nothing to change", trac: trac, milestones: `[{"id":7,"title":"2.0","description":"from Trac","due_date":"2020-05-01","state":"active"}]`},
		{name: "foreign, closed in GitLab only", trac: `{"name":"2.0"}`, milestones: `[{"id":7,"title":"2.0","description":"kept","state":"closed"}]`, conflict: true},
		{name: "foreign, closed in Trac only", trac: closed, milestones: `[{"id":7,"title":"2.0","description":"from Trac","state":"active"}]`, conflict: true},
		{name: "ours", trac: trac, milestones: edited, records: record("7", target)},
		{name: "ours was replaced", trac: trac, milestones: edited, records: record("6", target), conflict: true},
		{name: "ours in another project", trac: trac, milestones: edited, records: record("7", other), conflict: true},
		{name: "interrupted before it was closed", trac: closed, milestones: `[{"id":7,"title":"2.0","description":"from Trac","state":"active"}]`, records: record("0", target)},
		{name: "never created, foreign now", trac: trac, milestones: edited, records: record("0", target), conflict: true},
		{name: "older version", trac: trac, milestones: edited, issues: imported, state: executed},
		{name: "older version, newer dry-run", trac: trac, milestones: edited, issues: imported, state: "dry_run: true\n" + executed},
		{name: "older version, other project", trac: trac, milestones: edited, state: executed, conflict: true},
		{name: "milestones were disabled before", trac: trac, milestones: edited, issues: imported, state: "status: completed\nphases:\n  issues: {status: completed}\n", conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			for path, body := range map[string]string{
				"":            `{"id":1,"created_at":"2024-01-01T00:00:00Z"}`,
				"/issues":     "[]",
				"/milestones": tc.milestones,
			} {
				if path == "/issues" && tc.issues != "" {
					body = tc.issues
				}
				mux.HandleFunc("GET /api/v4/projects/1"+path, func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, body)
				})
			}
			client, cfg := targetFixture(t, mux)
			dir := cfg.ExportOptions.ExportDir
			cfg.ProjectDir = dir
			cfg.ImportOptions.ImportWiki, cfg.ImportOptions.ImportMilestones = false, !tc.disabled
			writeFixture(t, filepath.Join(dir, "milestones", "milestone-2.0.json"), tc.trac)
			if tc.records != "" {
				writeFixture(t, milestoneRecordsPath(cfg), tc.records)
			}
			if tc.state != "" {
				writeFixture(t, filepath.Join(dir, "state", "migration.yaml"), tc.state)
			}

			present, err := checkFixtureTarget(t, client, cfg)
			if !tc.conflict && err != nil {
				t.Fatalf("unexpected conflict: %v", err)
			}
			if tc.conflict && (err == nil || !strings.Contains(err.Error(), `milestone "2.0"`)) {
				t.Fatalf("err = %v, want it to name the milestone", err)
			}
			if tc.conflict || tc.disabled || tc.records != "" {
				return
			}
			// A real run keeps that answer once the records exist.
			if err := StartMilestoneRecords(client, cfg, 1, present); err != nil {
				t.Fatal(err)
			}
			if _, err := checkFixtureTarget(t, client, cfg); err != nil {
				t.Fatalf("after the records were written: %v", err)
			}
		})
	}
}

// A run can die, or lose GitLab's answer, after a milestone was created. The
// rerun must recognize it, and still do so after somebody edits it.
func TestMilestoneIsOursAfterInterruption(t *testing.T) {
	var stored map[string]any
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": 1, "created_at": "2024-01-01T00:00:00Z"})
	})
	mux.HandleFunc("GET /api/v4/projects/1/issues", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{}) })
	mux.HandleFunc("GET /api/v4/projects/1/milestones", func(w http.ResponseWriter, _ *http.Request) {
		list := []any{}
		if stored != nil {
			list = append(list, stored)
		}
		reply(w, list)
	})
	mux.HandleFunc("POST /api/v4/projects/1/milestones", func(w http.ResponseWriter, r *http.Request) {
		stored = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&stored)
		stored["id"], stored["state"] = 7, "active"
		http.Error(w, "gone", http.StatusBadRequest)
	})
	mux.HandleFunc("PUT /api/v4/projects/1/milestones/7", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["description"] != nil {
			stored["description"] = in["description"]
		}
		if in["state_event"] == "close" {
			stored["state"] = "closed"
		}
		reply(w, stored)
	})
	client, cfg := targetFixture(t, mux)
	cfg.ImportOptions.ImportWiki, cfg.ImportOptions.ImportMilestones = false, true
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "milestones", "milestone-2.0.json"),
		`{"name":"2.0","description":"from Trac","completed_date":"2020-05-01T16:00:00Z"}`)

	if _, err := ImportMilestones(client, cfg); err == nil {
		t.Fatal("the lost answer was not reported")
	}
	for _, edit := range []string{"", "edited in GitLab"} {
		if edit != "" {
			stored["description"] = edit
		}
		if _, err := checkFixtureTarget(t, client, cfg); err != nil {
			t.Fatalf("edit %q: %v", edit, err)
		}
		if res, err := ImportMilestones(client, cfg); err != nil || res.Completed != 1 {
			t.Fatalf("edit %q: %+v, %v", edit, res, err)
		}
		if stored["state"] != "closed" || stored["description"] != "from Trac" {
			t.Fatalf("edit %q: milestone = %v", edit, stored)
		}
	}
}
