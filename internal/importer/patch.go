package importer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// AuthorPatchRow is one issue/note author reassignment.
type AuthorPatchRow struct {
	Kind     string `json:"kind"`
	IID      int64  `json:"iid,omitempty"`
	NoteID   int64  `json:"note_id,omitempty"`
	AuthorID int64  `json:"author_id"`
}

// BuildAuthorPatch resolves the author IDs recorded during import. It fails when
// GitLab does not answer a lookup: the script would silently lack those authors.
func BuildAuthorPatch(cfg *config.Config, client *gitlab.Client) ([]AuthorPatchRow, []string, error) {
	users, err := identity.LoadFile(cfg.ImportOptions.UsersFile)
	if err != nil {
		return nil, nil, fmt.Errorf("load identity mapping: %w", err)
	}
	resolver := identity.NewResolver(client, cfg.GitLab.ProjectID)

	var rows []AuthorPatchRow
	var unresolved []string

	notesPath := filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json")
	noteMap, err := loadNoteMapping(notesPath)
	if err != nil {
		return nil, nil, err
	}
	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	noteMap.forTarget(TargetKey(project))
	for _, record := range noteMap.Notes {
		authorID, err := ResolveAuthor(users, resolver, record.Author)
		if err != nil {
			return nil, nil, err
		}
		if authorID == 0 {
			authorID = record.AuthorID
		}
		if authorID == 0 {
			unresolved = append(unresolved, fmt.Sprintf("note #%d (%s)", record.NoteID, record.Author))
			continue
		}
		rows = append(rows, AuthorPatchRow{Kind: "note", NoteID: record.NoteID, AuthorID: authorID})
	}

	tickets, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return nil, nil, fmt.Errorf("read tickets: %w", err)
	}
	for _, data := range tickets {
		var ticket IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			return nil, nil, fmt.Errorf("parse ticket: %w", err)
		}
		if strings.TrimSpace(ticket.Attributes.Reporter) == "" {
			continue
		}
		authorID, err := ResolveAuthor(users, resolver, ticket.Attributes.Reporter)
		if err != nil {
			return nil, nil, err
		}
		if authorID == 0 {
			unresolved = append(unresolved, fmt.Sprintf("issue #%d (%s)", ticket.ID, ticket.Attributes.Reporter))
			continue
		}
		rows = append(rows, AuthorPatchRow{Kind: "issue", IID: int64(ticket.ID), AuthorID: authorID})
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Kind != rows[j].Kind {
			return rows[i].Kind < rows[j].Kind
		}
		if rows[i].Kind == "issue" {
			return rows[i].IID < rows[j].IID
		}
		return rows[i].NoteID < rows[j].NoteID
	})

	return rows, unresolved, nil
}

// EmptyPatchReason says why a patch without rows has no author to change. It is
// "" when there are rows. The CLI and the wizard then show it instead of a script.
func EmptyPatchReason(rows []AuthorPatchRow, unresolved []string) string {
	if len(rows) > 0 {
		return ""
	}
	if len(unresolved) == 0 {
		return "No author to change: there is no exported ticket with a reporter and no imported comment."
	}
	return "No author to change: no author of an issue or comment is mapped to an existing GitLab user. " +
		"To restore authors, map them in mappings/users.yaml, execute the migration again, then generate the patch again."
}

// RenderAuthorPatch returns the Ruby script that applies the rows.
func RenderAuthorPatch(rows []AuthorPatchRow, projectID int, apply bool) string {
	if rows == nil {
		rows = []AuthorPatchRow{} // null has no each in Ruby
	}
	data, _ := json.Marshal(rows)
	dryRun := "true"
	if apply {
		dryRun = "false"
	}
	return fmt.Sprintf(`require "json"
DRY_RUN = %s
PROJECT_ID = %d
ROWS = JSON.parse(%%q(%s))
changed = 0
ROWS.each do |row|
  if row["kind"] == "issue"
    record = Issue.find_by(project_id: PROJECT_ID, iid: row["iid"])
    label = "issue ##{row["iid"]}"
  else
    record = Note.find_by(id: row["note_id"])
    label = "note ##{row["note_id"]}"
  end
  unless record
    puts "skip #{label}: not found"
    next
  end
  if record.author_id == row["author_id"]
    puts "ok   #{label}: author_id already #{row["author_id"]}"
    next
  end
  puts "set  #{label}: author_id #{record.author_id} -> #{row["author_id"]}"
  changed += 1
  record.update_column(:author_id, row["author_id"]) unless DRY_RUN
end
puts "#{DRY_RUN ? "DRY RUN" : "APPLIED"}: #{changed} record(s)"
`, dryRun, projectID, data)
}

// RenderShell wraps the Ruby script in a copy-pasteable shell block. The runner
// reads the code from stdin, not from a file: blocks that run at the same time
// cannot run each other's code, the git user needs no access to a file of root,
// and nothing is left to delete. The runner is the last command, so the block
// exits with its status.
func RenderShell(ruby, container string, omnibus bool) string {
	inner := fmt.Sprintf("gitlab-rails runner - <<'RUBY'\n%s\nRUBY\n", ruby)
	if omnibus {
		return "bash -s <<'SCRIPT'\n" + inner + "SCRIPT\n"
	}
	return fmt.Sprintf("docker exec -i %s bash -s <<'SCRIPT'\n%sSCRIPT\n", container, inner)
}
