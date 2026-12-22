package importer

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Only a 404 means that an issue does not exist. Any other answer is a failure
// of that issue, and the next run tries it again.
func TestFailedIssueLookupIsNotAMissingIssue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
		dryRun   bool
		status   int // answer to the lookup, 0 for the real one
		failed   bool
	}{
		{"dry-run, forbidden", true, true, http.StatusForbidden, true},
		{"execute, forbidden", true, false, http.StatusForbidden, true},
		{"execute, forbidden, issue missing", false, false, http.StatusForbidden, true},
		{"dry-run, not found", false, true, 0, false},
		{"execute, not found", false, false, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTarget{milestoneState: "active"}
			if tc.existing {
				fake.issue = map[string]any{"id": 9, "iid": 1, "title": "Old title", "state": "opened"}
			}
			status, writes := tc.status, 0
			gitlab := fake.mux()
			mux := http.NewServeMux()
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					writes++
				}
				if status != 0 && r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects/1/issues/1" {
					http.Error(w, `{"message":"no access today"}`, status)
					return
				}
				gitlab.ServeHTTP(w, r)
			})
			client, cfg := targetFixture(t, mux)
			writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
				`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z","Attributes":{"summary":"T"}}`)

			cfg.DryRun = tc.dryRun
			res, err := ImportIssues(client, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if tc.failed {
				if res.Failed != 1 || res.Completed != 0 || writes != 0 {
					t.Fatalf("%+v, %d writes; want one failure and no writes", res, writes)
				}
				for _, want := range []string{"look up issue 1", "403", "no access today"} {
					if !strings.Contains(res.Errors[0], want) {
						t.Errorf("error %q does not name %q", res.Errors[0], want)
					}
				}
			} else if res.Failed != 0 || res.Completed != 1 || tc.dryRun != (writes == 0) {
				t.Fatalf("%+v, %d writes", res, writes)
			}

			status, cfg.DryRun = 0, false
			if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 || res.Completed != 1 {
				t.Fatalf("next run: %+v, %v", res, err)
			}
			if fake.issue["title"] != "T" {
				t.Fatalf("next run left the issue as %v", fake.issue)
			}
		})
	}
}
