package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	gitlabClient "gitlab.com/gitlab-org/api/client-go"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// retiredTarget marks records written before records carried a target, once
// they are known not to belong to the current project.
const retiredTarget = "unknown"

// TargetKey identifies a GitLab project in the note and upload records. It uses
// the project's ID and creation time, not its URL or path: those change on a
// rename or a move to https, and a resumed run would then import everything twice.
func TargetKey(project *gitlabClient.Project) string {
	if project.CreatedAt == nil {
		return fmt.Sprintf("%d", project.ID)
	}
	return fmt.Sprintf("%d@%s", project.ID, project.CreatedAt.UTC().Format(time.RFC3339Nano))
}

// SplitByTarget separates the records of one target from all others. Records
// without a target come from older versions and count as the current target's.
func SplitByTarget[T any](records []T, target string, of func(T) string) (mine, others []T) {
	for _, r := range records {
		if t := of(r); t == "" || t == target {
			mine = append(mine, r)
		} else {
			others = append(others, r)
		}
	}
	return mine, others
}

// CheckTarget reports content in the target that a run would overwrite although
// this migration did not create it. The importer gives every issue its Trac
// creation time and every wiki page a "Trac version" footer, so anything at the
// same place without them belongs to someone else. Milestones carry no such mark,
// so the ones this migration created are recorded in trac-milestones.json. It also
// reports Trac wiki pages that would overwrite each other. It
// returns how many exported tickets are already in the target. It only reads.
func CheckTarget(client *gitlab.Client, cfg *config.Config, projectID any, issues []*gitlab.Issue) (int, error) {
	var conflicts []string
	byIID := make(map[int64]*gitlab.Issue, len(issues))
	for _, issue := range issues {
		byIID[issue.IID] = issue
	}

	present := 0
	if len(issues) > 0 {
		in := LoadInTrac(cfg)
		// Also those gone from Trac: an issue of one shows that this migration
		// wrote to the target.
		tickets, err := readTicketFiles(cfg, func(string) bool { return true })
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, fmt.Errorf("read tickets: %w", err)
		}
		for _, data := range tickets {
			var ticket IssueRaw
			if err := json.Unmarshal(data, &ticket); err != nil {
				return 0, fmt.Errorf("parse ticket: %w", err)
			}
			issue, ok := byIID[int64(ticket.ID)]
			if !ok {
				continue
			}
			created, err := time.Parse(time.RFC3339, ticket.TimeCreated)
			if err == nil && issue.CreatedAt != nil && issue.CreatedAt.Sub(created).Abs() <= 2*time.Second {
				present++
				continue
			}
			if !in.TicketGone(issue.IID) { // nothing is written there
				conflicts = append(conflicts, fmt.Sprintf("issue #%d %q", issue.IID, issue.Title))
			}
		}
	}

	if cfg.ImportOptions.ImportMilestones {
		milestones, err := foreignMilestones(client, cfg, projectID, present)
		if err != nil {
			return 0, err
		}
		conflicts = append(conflicts, milestones...)
	}

	var problems []string
	if cfg.ImportOptions.ImportWiki {
		foreign, others, err := wikiConflicts(client, cfg, projectID)
		if err != nil {
			return 0, err
		}
		conflicts = append(conflicts, foreign...)
		problems = others
	}
	if len(conflicts) > 0 {
		problems = append(problems, foreignContent(conflicts))
	}
	if len(problems) > 0 {
		return present, errors.New(strings.Join(problems, "; "))
	}
	return present, nil
}

func foreignContent(conflicts []string) string {
	sort.Strings(conflicts)
	shown := conflicts
	if len(shown) > 5 {
		shown = shown[:5]
	}
	more := ""
	if n := len(conflicts) - len(shown); n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return fmt.Sprintf("the target project has content this migration did not create and would overwrite: %s%s; use an empty project", strings.Join(shown, ", "), more)
}

// wikiConflicts lists the wiki pages this migration did not create and, as whole
// messages, the Trac pages that would overwrite each other's GitLab page.
func wikiConflicts(client *gitlab.Client, cfg *config.Config, projectID any) (foreign, problems []string, err error) {
	exported, err := WikiPages(cfg)
	if err != nil || len(exported) == 0 {
		return nil, nil, err
	}
	pages := importedWikiPages(cfg, exported)
	byKey := wikiPagesByKey(pages)
	if err := wikiCollisions(byKey); err != nil {
		problems = append(problems, err.Error())
	}
	existing, err := client.ListWikis(projectID, true)
	if err != nil {
		return nil, nil, fmt.Errorf("list existing wiki pages: %w", err)
	}
	if len(existing) == 0 {
		return nil, problems, nil
	}
	project, err := client.GetProject(projectID)
	if err != nil {
		return nil, nil, err
	}
	owners, err := LoadWikiOwners(cfg, TargetKey(project))
	if err != nil {
		return nil, nil, err
	}
	bySlug := wikiBySlug(existing)
	var taken []string
	for name := range pages {
		key := WikiSlugKey(name)
		current, ok := bySlug[key]
		if !ok {
			continue
		}
		if !strings.Contains(current.Content, wikiFooterMark) {
			foreign = append(foreign, fmt.Sprintf("wiki page %q", name))
		} else if owner, _ := owners.Owner(current); owner != name && len(byKey[key]) == 1 { // more than one is reported above
			taken = append(taken, takenWikiPage(name, current, owner))
		}
	}
	sort.Strings(taken)
	return foreign, append(problems, taken...), nil
}

// takenWikiPage says why the Trac page name must not overwrite current. owner is
// the Trac page it was imported from, "" when that is not certain.
func takenWikiPage(name string, current *gitlab.Wiki, owner string) string {
	from := "may come from another Trac page"
	if owner != "" {
		from = fmt.Sprintf("was imported from the Trac page %q", owner)
	}
	return fmt.Sprintf("the Trac wiki page %q would overwrite the GitLab wiki page %q, which %s; rename or delete that page in GitLab and run again", name, current.Slug, from)
}

// RetireUntaggedRecords marks records from older versions as belonging to
// another project. Call it only when the target holds none of the tickets:
// their notes and uploads cannot be there either.
func RetireUntaggedRecords(cfg *config.Config) error {
	dir := cfg.ExportOptions.ExportDir

	path := filepath.Join(dir, "trac-notes.json")
	notes, err := loadNoteMapping(path)
	if err != nil {
		return err
	}
	changed := false
	for i := range notes.Notes {
		if notes.Notes[i].Target == "" {
			notes.Notes[i].Target, changed = retiredTarget, true
		}
	}
	if changed {
		if err := saveNoteMapping(path, notes); err != nil {
			return err
		}
	}

	path = filepath.Join(dir, "trac-attachments.json")
	uploads, err := loadAttachmentMapping(path)
	if err != nil {
		return err
	}
	changed = false
	for i := range uploads.Attachments {
		if uploads.Attachments[i].Target == "" {
			uploads.Attachments[i].Target, changed = retiredTarget, true
		}
	}
	if changed {
		if err := saveAttachmentMapping(path, uploads); err != nil {
			return err
		}
	}

	path = filepath.Join(dir, "trac-wiki-attachments.json")
	wiki, err := loadWikiAttachmentMapping(path)
	if err != nil {
		return err
	}
	changed = false
	for i := range wiki.Attachments {
		if wiki.Attachments[i].Target == "" {
			wiki.Attachments[i].Target, changed = retiredTarget, true
		}
	}
	if changed {
		return saveWikiAttachmentMapping(path, wiki)
	}
	return nil
}
