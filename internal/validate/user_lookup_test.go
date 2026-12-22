package validate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// When GitLab does not answer the lookup of a user, the report must not pass as
// if the author had no user. It says so once, not for every issue.
func TestFailedUserLookupFailsTheReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v4/users" && r.URL.Query().Get("username") == "bob.gl" {
			http.Error(w, `{"message":"no access today"}`, http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	users, err := identity.Parse([]byte("users:\n  bob:\n    trac_username: bob\n    gitlab: bob.gl\n  carl:\n    trac_username: carl\n    gitlab: nobody\n"))
	if err != nil {
		t.Fatal(err)
	}
	for author, want := range map[string]int{"bob": 1, "carl": 0, "dora": 0} {
		report, resolver := &Report{}, identity.NewResolver(client, 1)
		for id := 1; id <= 3; id++ {
			ticket := importer.IssueRaw{ID: id}
			ticket.Attributes.Reporter, ticket.Attributes.Owner = author, author
			issue := &gitlab.Issue{Description: importer.OwnerNote(author)}
			checkIssueAuthor(report, users, resolver, issue, ticket)
			checkIssueOwner(report, users, resolver, issue, ticket, true)
		}
		if len(report.Errors) != want || len(report.Warnings) != 0 || (want == 1 && !strings.Contains(report.Errors[0], "no access today")) {
			t.Errorf("%s: errors %q, warnings %q; want %d errors", author, report.Errors, report.Warnings, want)
		}
	}
}
