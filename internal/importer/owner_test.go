package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

const ownerUsers = `users:
  bob:
    trac_username: bob
    gitlab: bob.gl
  carl:
    trac_username: carl
    gitlab: carl.gl
  dora:
    trac_username: dora
    action: unresolved
  default:
    trac_username: "< default >"
    gitlab: bob.gl
`

func ownerFixture(t *testing.T) (*fakeTarget, *gitlab.Client, *config.Config, func(owner, status string)) {
	t.Helper()
	fake := &fakeTarget{
		milestoneState: "active",
		users:          map[string]int64{"bob.gl": 5, "carl.gl": 6},
		canRead:        map[int64]bool{5: true},
	}
	client, cfg := targetFixture(t, fake.mux())
	cfg.ImportOptions.AssignOwners = true
	writeFixture(t, cfg.ImportOptions.UsersFile, ownerUsers)
	return fake, client, cfg, func(owner, status string) {
		t.Helper()
		writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"),
			`{"ID":1,"TimeCreated":"2020-01-02T03:04:05Z","TimeChanged":"2020-01-02T03:04:05Z",
			"Attributes":{"summary":"T","description":"text","owner":"`+owner+`","status":"`+status+`"}}`)
	}
}

func importOnce(t *testing.T, client *gitlab.Client, cfg *config.Config) {
	t.Helper()
	if res, err := ImportIssues(client, cfg); err != nil || res.Completed != 1 || res.Failed != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
}

func assigneeID(fake *fakeTarget) int64 {
	list, _ := fake.issue["assignees"].([]any)
	if len(list) == 0 {
		return 0
	}
	return list[0].(map[string]any)["id"].(int64)
}

func TestTicketOwner(t *testing.T) {
	for _, tc := range []struct {
		name, owner string
		assignee    int64
		description string
	}{
		{"mapped", "bob", 5, "text"},
		{"mapped, cannot read the project", "carl", 0, "text\n\n---\n_Originally owned by carl_"},
		{"marked unresolved", "dora", 0, "text\n\n---\n_Originally owned by dora_"},
		{"not in the mapping", "erik", 0, "text\n\n---\n_Originally owned by erik_"},
		{"empty", "", 0, "text"},
		{"placeholder, even when mapped", "< default >", 0, "text"},
	} {
		for _, status := range []string{"new", "closed"} {
			for _, existing := range []bool{false, true} {
				name := tc.name + ", " + status
				if existing {
					name += ", imported before without its owner"
				}
				t.Run(name, func(t *testing.T) {
					fake, client, cfg, write := ownerFixture(t)
					write(tc.owner, status)
					state := map[string]string{"new": "opened", "closed": "closed"}[status]
					if existing {
						fake.issue = map[string]any{"id": 9, "iid": 1, "title": "T", "description": "text", "state": state}
					}

					cfg.DryRun = true
					importOnce(t, client, cfg)
					if fake.updates != 0 || assigneeID(fake) != 0 || (fake.issue != nil) != existing {
						t.Fatalf("the dry-run wrote: %+v", fake.issue)
					}

					cfg.DryRun = false
					for run := range 2 {
						importOnce(t, client, cfg)
						if got := assigneeID(fake); got != tc.assignee {
							t.Errorf("run %d: assignee %d, want %d", run, got, tc.assignee)
						}
						if got := fake.issue["description"]; got != tc.description {
							t.Errorf("run %d: description %q, want %q", run, got, tc.description)
						}
						if fake.issue["state"] != state {
							t.Errorf("run %d: state %v, want %s", run, fake.issue["state"], state)
						}
					}
				})
			}
		}
	}
}

// Without assign_owners nobody is assigned, so nobody gets an email, and the text
// names the owner. Turning it on later moves the owner from the text to the
// assignee; turning it off again takes nobody away.
func TestAssignOwnersOff(t *testing.T) {
	const named = "text\n\n---\n_Originally owned by bob_"
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new issue", true: "imported before without its owner"}[existing], func(t *testing.T) {
			fake, client, cfg, write := ownerFixture(t)
			write("bob", "closed")
			if existing {
				fake.issue = map[string]any{"id": 9, "iid": 1, "title": "T", "description": "text", "state": "closed"}
			}
			for run, step := range []struct {
				assign      bool
				assignee    int64
				description string
			}{{false, 0, named}, {false, 0, named}, {true, 5, "text"}, {false, 5, "text"}} {
				cfg.ImportOptions.AssignOwners = step.assign
				importOnce(t, client, cfg)
				if got := assigneeID(fake); got != step.assignee || fake.issue["description"] != step.description {
					t.Fatalf("run %d: assignee %d, description %q", run, got, fake.issue["description"])
				}
			}
		})
	}
}

func TestRerunKeepsAssigneeChangedInGitLab(t *testing.T) {
	for _, tc := range []struct {
		name     string
		assignee []any
		want     int64
	}{
		{"unassigned", []any{}, 0},
		{"reassigned", []any{map[string]any{"id": int64(8)}}, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, client, cfg, write := ownerFixture(t)
			write("bob", "new")
			importOnce(t, client, cfg)
			fake.issue["assignees"] = tc.assignee
			importOnce(t, client, cfg)
			if got := assigneeID(fake); got != tc.want || fake.updates != 0 {
				t.Fatalf("assignee %d, want %d; %d updates", got, tc.want, fake.updates)
			}
		})
	}
}

// An issue imported by an older version that somebody has assigned since keeps
// its assignee, and the owner goes into the text.
func TestOwnerDoesNotReplaceAnotherAssignee(t *testing.T) {
	fake, client, cfg, write := ownerFixture(t)
	write("bob", "new")
	fake.issue = map[string]any{"id": 9, "iid": 1, "title": "T", "description": "text", "state": "opened", "assignees": []any{map[string]any{"id": int64(8)}}}
	fake.notes = []fakeNote{{ID: 1, Body: "assigned to @bob.gl2", System: true}}
	importOnce(t, client, cfg)
	if assigneeID(fake) != 8 || !strings.Contains(fake.issue["description"].(string), "_Originally owned by bob_") {
		t.Fatalf("%+v", fake.issue)
	}
}

// Once the owner can read the project, a rerun assigns them and takes the line
// out of the text.
func TestRerunAssignsOwnerWhoGotAccess(t *testing.T) {
	fake, client, cfg, write := ownerFixture(t)
	write("carl", "closed")
	importOnce(t, client, cfg)
	fake.canRead[6] = true
	importOnce(t, client, cfg)
	if assigneeID(fake) != 6 || fake.issue["description"] != "text" {
		t.Fatalf("%+v", fake.issue)
	}
}

func TestOwnerFooterJoinsAuthorFooter(t *testing.T) {
	body := "text\n\n---\n_Originally by ann at 2020-01-02T03:04:05Z_"
	want := body + "\n\n_Originally owned by bob_"
	if got := withOwnerFooter(body, "bob"); got != want {
		t.Fatalf("got %q", got)
	}
	if got := withOwnerFooter(want, "bob"); got != want {
		t.Fatalf("footer duplicated: %q", got)
	}
}
