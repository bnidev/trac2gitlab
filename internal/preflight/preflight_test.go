package preflight

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

func TestRoleName(t *testing.T) {
	cases := map[int]string{50: "Owner", 40: "Maintainer", 30: "Developer", 20: "Reporter", 10: "Guest", 0: "None"}
	for level, want := range cases {
		if got := roleName(level); got != want {
			t.Errorf("roleName(%d) = %q, want %q", level, got, want)
		}
	}
}

func TestEvaluate(t *testing.T) {
	r := &Report{}
	r.evaluate()
	if r.Verdict != "READY" {
		t.Fatalf("empty verdict = %s", r.Verdict)
	}

	r.warn("w")
	r.evaluate()
	if r.Verdict != "READY WITH WARNINGS" {
		t.Fatalf("warning verdict = %s", r.Verdict)
	}

	r.fail(CheckTrac, "e")
	r.evaluate()
	if r.Verdict != "NOT READY" {
		t.Fatalf("error verdict = %s", r.Verdict)
	}

	r.Blocked = true
	r.evaluate()
	if r.Verdict != "BLOCKED" {
		t.Fatalf("blocked verdict = %s", r.Verdict)
	}
}

func TestMarkdown(t *testing.T) {
	r := &Report{Verdict: "READY", TracOK: true, GitLabOK: true, TimestampOK: true, Role: "Owner"}
	md := r.Markdown("proj")
	for _, want := range []string{"# Preflight — proj", "| Trac XML-RPC | ✓ |", "| Current role | Owner |", "STATUS: READY"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q\n%s", want, md)
		}
	}
}

func TestCheckGitLabUsers(t *testing.T) {
	const mapping = `users:
    a@x.test:
        trac_email: a@x.test
        gitlab: alice
    b@x.test:
        trac_email: b@x.test
        gitlab: bob
    c@x.test:
        trac_email: c@x.test
        gitlab: ghost
    d@x.test:
        trac_email: d@x.test
        gitlab: phantom
    e@x.test:
        trac_email: e@x.test
        action: unresolved
`
	cases := []struct {
		name string
		// users answers the instance-wide username search for a non-member.
		users      func(w http.ResponseWriter, username string)
		wantDetail []string
		notDetail  []string
		wantRow    string
	}{
		{
			name: "missing users are named",
			users: func(w http.ResponseWriter, username string) {
				if username == "bob" {
					_, _ = w.Write([]byte(`[{"id":12,"username":"bob"}]`))
					return
				}
				_, _ = w.Write([]byte(`[]`))
			},
			wantDetail: []string{"not found in GitLab (2)", "ghost (c@x.test)", "phantom (d@x.test)"},
			notDetail:  []string{"alice", "bob", "e@x.test"},
			wantRow:    "| GitLab users | 2 not found |",
		},
		{
			name: "a failed lookup is not reported as missing users",
			users: func(w http.ResponseWriter, _ string) {
				http.Error(w, `{"message":"403 Forbidden"}`, http.StatusForbidden)
			},
			wantDetail: []string{"could not look up the mapped usernames", "403"},
			notDetail:  []string{"not found in GitLab", "ghost"},
			wantRow:    "| GitLab users | lookup failed |",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v4/projects/5/members/all":
					_, _ = w.Write([]byte(`[{"id":11,"username":"alice"}]`))
				case "/api/v4/users":
					tc.users(w, r.URL.Query().Get("username"))
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			cfg := &config.Config{}
			cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
			client, err := gitlab.NewGitLabClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			users, err := identity.Parse([]byte(mapping))
			if err != nil {
				t.Fatal(err)
			}

			report := &Report{}
			checkGitLabUsers(report, identity.NewResolver(client, 5), users)
			report.evaluate()

			if len(report.Notices) != 1 || report.Notices[0].Name != "GitLab users" {
				t.Fatalf("want one GitLab users notice, got %+v", report.Notices)
			}
			detail := report.Notices[0].Detail
			for _, want := range tc.wantDetail {
				if !strings.Contains(detail, want) {
					t.Errorf("detail %q lacks %q", detail, want)
				}
			}
			for _, not := range tc.notDetail {
				if strings.Contains(detail, not) {
					t.Errorf("detail %q must not mention %q", detail, not)
				}
			}
			if len(report.Failures) > 0 || report.Verdict != "READY WITH WARNINGS" {
				t.Errorf("must warn, not block: verdict %s, errors %v", report.Verdict, report.Errors())
			}
			md := report.Markdown("proj")
			if !strings.Contains(md, detail) || !strings.Contains(md, tc.wantRow) {
				t.Errorf("reports/preflight.md must carry the warning and %q\n%s", tc.wantRow, md)
			}
		})
	}
}

func TestCheckGitLabUsersAllFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":11,"username":"alice"}]`))
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	users, err := identity.Parse([]byte("users:\n    a:\n        trac_username: a\n        gitlab: alice\n"))
	if err != nil {
		t.Fatal(err)
	}
	report := &Report{}
	checkGitLabUsers(report, identity.NewResolver(client, 5), users)
	if len(report.Notices) != 0 || len(report.Warnings) != 0 || report.GitLabUsers != "✓" {
		t.Fatalf("all users found must add nothing, got %+v", report)
	}
}

func TestCheckOwnerEmails(t *testing.T) {
	users, err := identity.Parse([]byte("users:\n  bob:\n    trac_username: bob\n    gitlab: bob\n  dora:\n    trac_username: dora\n    action: unresolved\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		authors []discover.Author
		want    string
	}{
		{"mapped owner", []discover.Author{{Name: "bob", Owned: 3}, {Name: "dora", Owned: 2}}, "mapped owner (3)"},
		{"nobody gets assigned", []discover.Author{{Name: "bob", Tickets: 1}, {Name: "dora", Owned: 2}, {Name: "erik", Owned: 1}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := &Report{}
			checkOwnerEmails(report, &discover.Result{Authors: tc.authors}, users)
			if got := strings.Join(report.Warnings, "\n"); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
				t.Fatalf("warnings %q, want %q", got, tc.want)
			}
		})
	}
}

// The command line names the command that writes the missing mapping.
func TestMissingMappingNamesTheCommand(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	cfg := &config.Config{ProjectDir: dir}
	cfg.Trac.BaseURL, cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.Project = srv.URL, srv.URL, "/api/v4", "g/p"
	cfg.ImportOptions.UsersFile = filepath.Join(dir, "mappings", "users.yaml")

	report := Run(cfg)
	want := "Identities: mappings/users.yaml is missing; run: trac2gitlab discover --project-dir " + dir + " --write-users mappings/users.yaml"
	if !slices.Contains(report.Errors(), want) || !strings.Contains(report.Markdown("proj"), "- ✗ "+want+"\n") {
		t.Errorf("errors %q lack %q", report.Errors(), want)
	}
	if report.Verdict != "NOT READY" {
		t.Errorf("verdict %s", report.Verdict)
	}
}

func TestWikiPagesIncludedAgain(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	cfg := &config.Config{ProjectDir: t.TempDir()}
	cfg.Trac.BaseURL, cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.Project = srv.URL, srv.URL, "/api/v4", "g/p"
	if err := state.SaveExport(cfg.ProjectDir, state.Export{Status: state.StatusCompleted, WikiExcluded: []state.ExcludedPage{{Name: "Guide", Author: "trac"}}}); err != nil {
		t.Fatal(err)
	}
	isWiki := func(n Notice) bool { return n.Name == "Wiki pages" && strings.Contains(n.Detail, "(1): Guide.") }
	report := Run(cfg)
	if !slices.ContainsFunc(report.Notices, isWiki) || slices.ContainsFunc(report.Failures, isWiki) {
		t.Errorf("want a warning about Guide, got %+v and failures %+v", report.Notices, report.Failures)
	}
	cfg.ExportOptions.WikiExcludeAuthors = []string{"trac"}
	if report := Run(cfg); slices.ContainsFunc(report.Notices, isWiki) {
		t.Errorf("Guide is still excluded: %+v", report.Notices)
	}
}
