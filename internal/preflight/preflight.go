// Package preflight performs read-only migration readiness checks.
package preflight

import (
	"fmt"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

type Report struct {
	Verdict     string
	TracOK      bool
	GitLabOK    bool
	TimestampOK bool
	Blocked     bool
	Role        string
	// Target is the importer.TargetKey of the GitLab project, "" when not reached.
	Target       string
	TargetIssues int
	// TargetConflict says what in the target a run would overwrite.
	TargetConflict string
	Unresolved     int
	// GitLabUsers says whether the mapped usernames were found in GitLab.
	GitLabUsers string
	Errors      []string
	Warnings    []string
	// Notices are the warnings about the export, also shown as rows in the wizard.
	Notices []Notice
}

type Notice struct{ Name, Detail string }

func (r *Report) fail(format string, args ...any) {
	r.Errors = append(r.Errors, fmt.Sprintf(format, args...))
}

func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

func (r *Report) notice(name, format string, args ...any) {
	r.warn(format, args...)
	r.Notices = append(r.Notices, Notice{name, fmt.Sprintf(format, args...)})
}

func (r *Report) evaluate() {
	switch {
	case r.Blocked:
		r.Verdict = "BLOCKED"
	case len(r.Errors) > 0:
		r.Verdict = "NOT READY"
	case len(r.Warnings) > 0:
		r.Verdict = "READY WITH WARNINGS"
	default:
		r.Verdict = "READY"
	}
}

func Run(cfg *config.Config) *Report {
	report := &Report{GitLabUsers: "not checked"}

	tracClient, err := trac.NewTracClient(cfg)
	if err != nil {
		report.fail("create Trac client: %v", err)
	} else {
		if err := tracClient.ValidateExpectedMethods(); err != nil {
			report.fail("Trac XML-RPC: %v", err)
		} else {
			report.TracOK = true
			// Only with a working endpoint: otherwise it repeats the failure above.
			if err := tracClient.ValidatePluginVersion(); err != nil {
				report.warn("Trac XML-RPC plugin: %v", err)
			}
		}
	}

	// resolver looks up the mapped usernames once the target project is known.
	var resolver *identity.Resolver
	emailsEnabled := false
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		report.fail("create GitLab client: %v", err)
	} else {
		project, err := client.GetTargetProject(cfg.GitLab)
		if err != nil {
			report.fail("GitLab project: %v", err)
		} else {
			report.GitLabOK = true
			report.Target = importer.TargetKey(project)
			resolver = identity.NewResolver(client, project.ID)
			emailsEnabled = project.EmailsEnabled
			checkGitLabRole(report, client, project.ID)
			checkCommits(report, client, project.ID, cfg)
			issues, err := client.ListProjectIssues(project.ID)
			if err != nil {
				report.fail("list target issues: %v", err)
			} else {
				report.TargetIssues = len(issues)
				if report.TargetIssues > 0 {
					report.warn("target project already has issues; exact Trac-to-GitLab IID parity requires a fresh empty project")
				}
				if _, err := importer.CheckTarget(client, cfg, project.ID, issues); err != nil {
					report.TargetConflict = err.Error()
					report.fail("%v", err)
				}
			}
		}
	}

	users, err := identity.LoadFile(cfg.ImportOptions.UsersFile)
	if err != nil {
		report.fail("identity mapping: %v", err)
	} else {
		report.Unresolved = len(users.Unresolved())
		if report.Unresolved > 0 {
			report.warn("%d unresolved identities; their content gets an explicit footer", report.Unresolved)
		}
		if resolver != nil {
			checkGitLabUsers(report, resolver, users)
		}
		if result, err := discover.Run(cfg); err != nil {
			report.notice("New authors", "could not compare the authors with the export: %v", err)
		} else {
			if missing := discover.Unlisted(result, users); len(missing) > 0 {
				names := make([]string, 0, len(missing))
				for _, author := range missing {
					names = append(names, author.Name)
				}
				report.notice("New authors", "not in mappings/users.yaml (%d): %s. Their content gets an explicit footer; run Discover authors again to add them", len(names), firstTen(names))
			}
			if emailsEnabled && cfg.ImportOptions.AssignOwners {
				checkOwnerEmails(report, result, users)
			}
		}
	}

	if long, err := importer.LongTitles(cfg); err != nil {
		report.notice("Ticket titles", "could not check the ticket titles: %v", err)
	} else if len(long) > 0 {
		names := make([]string, 0, len(long))
		for _, id := range long {
			names = append(names, fmt.Sprintf("#%d", id))
		}
		report.notice("Ticket titles", "longer than the 255 characters GitLab allows (%d): %s. They get shortened, and the full title goes into the description", len(names), firstTen(names))
	}

	if problem := state.ExportProblem(cfg.ProjectDir); problem != "" {
		report.notice("Export", "the last Trac export is incomplete, and what is missing will not be migrated: %s", problem)
	}

	report.evaluate()
	return report
}

// checkGitLabUsers warns about every mapped username GitLab does not know.
// It never suggests another name: identities are not guessed.
func checkGitLabUsers(report *Report, resolver *identity.Resolver, users *identity.Mapping) {
	_, missing, err := resolver.Check(users.Users())
	if err != nil {
		report.GitLabUsers = "lookup failed"
		report.notice("GitLab users", "could not look up the mapped usernames in GitLab, so they are not verified: %v", err)
		return
	}
	if len(missing) == 0 {
		report.GitLabUsers = "✓"
		return
	}
	report.GitLabUsers = fmt.Sprintf("%d not found", len(missing))
	names := make([]string, 0, len(missing))
	for _, user := range missing {
		names = append(names, fmt.Sprintf("%s (%s)", user.GitLab, user.Key))
	}
	report.notice("GitLab users", "mapped usernames not found in GitLab (%d): %s. Their authorship will not be restored; correct the username in mappings/users.yaml or mark the entry unresolved", len(names), strings.Join(names, ", "))
}

// checkOwnerEmails warns that the import will email real people: GitLab
// notifies an assignee about the new issue, its comments and its closing.
func checkOwnerEmails(report *Report, result *discover.Result, users *identity.Mapping) {
	owned := 0
	for _, author := range result.Authors {
		if user, ok := users.Resolve(author.Name); ok && user.Resolved() {
			owned += author.Owned
		}
	}
	if owned > 0 {
		report.notice("Notification emails", "tickets with a mapped owner (%d) get assigned, and GitLab emails the assignees about each issue and its comments. To prevent that, turn off email notifications in the GitLab project settings during the migration, or set import_options.assign_owners to false", owned)
	}
}

// maxCommits limits the commits preflight looks up, one request each.
const maxCommits = 500

// checkCommits warns about Git commits that the imported text will link to but
// the GitLab project does not have. A repository that was not pushed yet lacks
// all of them.
func checkCommits(report *Report, client *gitlab.Client, projectID any, cfg *config.Config) {
	const name = "Git commits"
	commits, err := importer.LinkedCommits(cfg)
	if err != nil {
		report.notice(name, "could not check the links to Git commits: %v", err)
		return
	}
	checked := commits[:min(len(commits), maxCommits)]
	missing, err := client.MissingCommits(projectID, checked)
	if err != nil {
		report.notice(name, "could not look up the mapped Git commits in GitLab, so they are not verified: %v", err)
		return
	}
	if len(missing) == 0 {
		return
	}
	of := fmt.Sprintf("%d of %d", len(missing), len(checked))
	if len(checked) < len(commits) {
		of += fmt.Sprintf(" checked, %d in total", len(commits))
	}
	for i, sha := range missing {
		missing[i] = sha[:min(len(sha), 12)]
	}
	report.notice(name, "mapped commits not found in the GitLab project (%s): %s. Links to them would lead nowhere; push the converted repository with its commits unchanged, or correct the changeset mapping", of, firstTen(missing))
}

func firstTen(names []string) string {
	if len(names) <= 10 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:10], ", "), len(names)-10)
}

func checkGitLabRole(report *Report, client *gitlab.Client, projectID any) {
	current, err := client.GetCurrentUser()
	if err != nil {
		report.fail("get current GitLab user: %v", err)
		return
	}
	if current.IsAdmin {
		report.Role = "Administrator"
		report.TimestampOK = true
		return
	}

	members, err := client.GetProjectMembers(projectID)
	if err != nil {
		report.fail("list project members: %v", err)
		return
	}
	report.Role = "None"
	for _, member := range members {
		if member.ID == current.ID {
			level := int(member.AccessLevel)
			report.Role = roleName(level)
			report.TimestampOK = level >= 50
			break
		}
	}
	if !report.TimestampOK {
		report.Blocked = true
		report.fail("current role %s cannot set historical timestamps; Owner or Administrator is required", report.Role)
	}
}

func roleName(level int) string {
	switch level {
	case 50:
		return "Owner"
	case 40:
		return "Maintainer"
	case 30:
		return "Developer"
	case 20:
		return "Reporter"
	case 10:
		return "Guest"
	case 5:
		return "Minimal access"
	default:
		return "None"
	}
}

func (r *Report) Markdown(project string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Preflight — %s\n\n", project)
	fmt.Fprintf(&b, "**Date:** %s\n\n", time.Now().UTC().Format(time.RFC3339))
	b.WriteString("| Check | Result |\n")
	b.WriteString("|---|---|\n")
	fmt.Fprintf(&b, "| Trac XML-RPC | %s |\n", check(r.TracOK))
	fmt.Fprintf(&b, "| GitLab project | %s |\n", check(r.GitLabOK))
	fmt.Fprintf(&b, "| Current role | %s |\n", r.Role)
	fmt.Fprintf(&b, "| Historical timestamps | %s |\n", check(r.TimestampOK))
	fmt.Fprintf(&b, "| Target issues | %d |\n", r.TargetIssues)
	fmt.Fprintf(&b, "| Unresolved identities | %d |\n", r.Unresolved)
	if r.GitLabUsers != "" {
		fmt.Fprintf(&b, "| GitLab users | %s |\n", r.GitLabUsers)
	}
	b.WriteString("| Author patch | manual (`trac2gitlab patch`) |\n\n")

	if len(r.Errors) > 0 {
		b.WriteString("## Errors\n\n")
		for _, msg := range r.Errors {
			fmt.Fprintf(&b, "- ✗ %s\n", msg)
		}
		b.WriteString("\n")
	}
	if len(r.Warnings) > 0 {
		b.WriteString("## Warnings\n\n")
		for _, msg := range r.Warnings {
			fmt.Fprintf(&b, "- ⚠ %s\n", msg)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "STATUS: %s\n", r.Verdict)
	return b.String()
}

func check(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}
