package importer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	gitlabClient "gitlab.com/gitlab-org/api/client-go"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/utils"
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
// so the ones this migration created are recorded in trac-milestones.json. It
// returns how many exported tickets are already in the target. It only reads.
func CheckTarget(client *gitlab.Client, cfg *config.Config, projectID any, issues []*gitlab.Issue) (int, error) {
	var conflicts []string
	byIID := make(map[int64]*gitlab.Issue, len(issues))
	for _, issue := range issues {
		byIID[issue.IID] = issue
	}

	present := 0
	ticketsDir := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
	if _, err := os.Stat(ticketsDir); err == nil && len(issues) > 0 {
		tickets, err := utils.ReadFilesFromDir(ticketsDir, ".json", os.Stderr)
		if err != nil {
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
			conflicts = append(conflicts, fmt.Sprintf("issue #%d %q", issue.IID, issue.Title))
		}
	}

	if cfg.ImportOptions.ImportMilestones {
		milestones, err := foreignMilestones(client, cfg, projectID, present)
		if err != nil {
			return 0, err
		}
		conflicts = append(conflicts, milestones...)
	}

	if cfg.ImportOptions.ImportWiki {
		wiki, err := foreignWikiPages(client, cfg, projectID)
		if err != nil {
			return 0, err
		}
		conflicts = append(conflicts, wiki...)
	}

	if len(conflicts) == 0 {
		return present, nil
	}
	sort.Strings(conflicts)
	shown := conflicts
	if len(shown) > 5 {
		shown = shown[:5]
	}
	more := ""
	if n := len(conflicts) - len(shown); n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return present, fmt.Errorf("the target project has content this migration did not create and would overwrite: %s%s; use an empty project", strings.Join(shown, ", "), more)
}

func foreignWikiPages(client *gitlab.Client, cfg *config.Config, projectID any) ([]string, error) {
	pages, err := CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil || len(pages) == 0 {
		return nil, err
	}
	existing, err := client.ListWikis(projectID, true)
	if err != nil {
		return nil, fmt.Errorf("list existing wiki pages: %w", err)
	}
	bySlug := wikiBySlug(existing)
	var foreign []string
	for name, page := range pages {
		if cfg.ExportOptions.WikiExcluded(name, page.Meta.Author) {
			continue
		}
		if current, ok := bySlug[WikiSlugKey(name)]; ok && !strings.Contains(current.Content, wikiFooterMark) {
			foreign = append(foreign, fmt.Sprintf("wiki page %q", name))
		}
	}
	return foreign, nil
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
