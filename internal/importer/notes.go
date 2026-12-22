package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// noteFooterMark starts the footer of a note whose author has no GitLab user.
const noteFooterMark = "\n\n---\n_Originally by "

type ticketWithComments struct {
	ID          int64                 `json:"ID"`
	Comments    []trac.ChangeLogEntry `json:"Comments"`
	Attachments []trac.Attachment     `json:"Attachments"`
}

type noteRecord struct {
	Key       string    `json:"key"`
	TicketID  int64     `json:"ticket_id"`
	NoteID    int64     `json:"note_id"`
	Author    string    `json:"author"`
	AuthorID  int64     `json:"author_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Target    string    `json:"target,omitempty"`
}

type noteMapping struct {
	Notes []noteRecord `json:"notes"`
	// others are records of other GitLab projects, kept for a later run there.
	others []noteRecord
}

func (m *noteMapping) forTarget(target string) {
	m.Notes, m.others = SplitByTarget(m.Notes, target, func(r noteRecord) string { return r.Target })
	// Older versions recorded comments GitLab had swallowed as a command, without
	// a note ID. They were never stored, so import them again.
	m.Notes = slices.DeleteFunc(m.Notes, func(r noteRecord) bool { return r.NoteID == 0 })
}

func ImportNotes(client *gitlab.Client, cfg *config.Config) (Result, error) {
	var result Result

	refs, err := loadReferences(cfg)
	if err != nil {
		return result, err
	}

	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return result, err
	}

	usersFile := cfg.ImportOptions.UsersFile
	if usersFile == "" {
		usersFile = "mappings/users.yaml"
	}
	users, err := identity.LoadFile(usersFile)
	if err != nil {
		return result, fmt.Errorf("load identity mapping: %w", err)
	}
	resolver := identity.NewResolver(client, project.ID)

	notesPath := filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json")
	noteMap, err := loadNoteMapping(notesPath)
	if err != nil {
		return result, err
	}
	target := TargetKey(project)
	noteMap.forTarget(target)
	existing := make(map[string]int64, len(noteMap.Notes)) // note ID by key
	for _, record := range noteMap.Notes {
		existing[record.Key] = record.NoteID
	}

	uploads, err := loadTicketUploads(client, cfg, project.ID, target)
	if err != nil {
		return result, err
	}

	// Ask GitLab for notes only where an issue has some: on a first run none do.
	issues, err := client.ListProjectIssues(project.ID)
	if err != nil {
		return result, fmt.Errorf("list issues: %w", err)
	}
	hasNotes := make(map[int64]bool, len(issues))
	for _, issue := range issues {
		hasNotes[issue.IID] = issue.UserNotesCount > 0
	}

	tickets, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return result, fmt.Errorf("read tickets: %w", err)
	}

	parsed := make([]ticketWithComments, 0, len(tickets))
	for _, data := range tickets {
		var ticket ticketWithComments
		if err := json.Unmarshal(data, &ticket); err != nil {
			return result, fmt.Errorf("parse ticket: %w", err)
		}
		parsed = append(parsed, ticket)
		for _, comment := range ticket.Comments {
			if comment.Time.IsZero() {
				continue
			}
			if _, ok := CommentBody(comment); ok {
				result.Total++
				continue
			}
			if skippedContent(comment) {
				result.Skipped++
			}
		}
	}

	done := 0
	for _, ticket := range parsed {
		attachmentURL := ticketAttachmentURL(ticket.ID, uploads.index)
		stored := storedNotes{client: client, projectID: project.ID, issueIID: ticket.ID, loaded: !hasNotes[ticket.ID], attachmentURL: attachmentURL}
		for i, comment := range ticket.Comments {
			if comment.Time.IsZero() {
				continue
			}
			body, ok := CommentBody(comment)
			if !ok {
				continue
			}
			cfg.ReportProgress(done, result.Total)
			done++

			if cfg.ImportOptions.ImportAttachments && !cfg.DryRun {
				if err := uploads.uploadReferenced(ticket.ID, ticket.Attachments, body); err != nil {
					result.fail(err)
					return result, err
				}
			}

			key := noteKey(ticket.ID, comment.Time, comment.Author, body)
			if noteID, ok := existing[key]; ok {
				if err := stored.rewriteRefs(refs, noteID, body, cfg.DryRun); err != nil {
					result.fail(err)
					slog.Error("Failed to update note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
				result.Completed++
				continue
			}
			if cfg.DryRun {
				slog.Info("dry-run: would create note", "ticket", ticket.ID, "index", i)
				result.Completed++
				continue
			}

			exported := body
			body, _ = ticketText(refs, body, attachmentURL)
			authorID := ResolveAuthor(users, resolver, comment.Author)
			plain := body
			footer := fmt.Sprintf(noteFooterMark+"%s at %s_", comment.Author, comment.Time.Format(time.RFC3339))
			if authorID == 0 {
				body += footer
			}

			// Imported before with other text, for example converted by an older
			// version: change that note instead of adding a second one.
			if record := noteMap.sameComment(ticket.ID, comment.Time, comment.Author); record != nil {
				if err := client.UpdateIssueNote(project.ID, ticket.ID, record.NoteID, body); err != nil {
					result.fail(err)
					slog.Error("Failed to update note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
				record.Key, record.AuthorID = key, authorID
				existing[key] = record.NoteID
				if err := saveNoteMapping(notesPath, noteMap); err != nil {
					result.fail(err)
					return result, err
				}
				result.Completed++
				continue
			}

			// A run that died, or lost GitLab's answer, can leave a note that was
			// never recorded. Take it over instead of creating it again.
			noteID, err := stored.find(comment.Time, plain, plain+footer)
			if err != nil {
				result.fail(err)
				slog.Error("Failed to look up notes", "ticket", ticket.ID, "errorMsg", err)
				continue
			}
			if noteID == 0 {
				note, err := client.CreateIssueNote(project.ID, ticket.ID, &gitlab.CreateIssueNoteOptions{
					Body:      &body,
					CreatedAt: &comment.Time,
				})
				if err == nil && note.ID == 0 {
					err = fmt.Errorf("ticket %d: GitLab accepted comment %d but stored no note", ticket.ID, i+1)
				}
				if err != nil {
					result.fail(err)
					slog.Error("Failed to create note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
				noteID = note.ID
			} else if err := stored.rewriteRefs(refs, noteID, exported, false); err != nil {
				result.fail(err)
				slog.Error("Failed to update note", "ticket", ticket.ID, "index", i, "errorMsg", err)
				continue
			}

			noteMap.Notes = append(noteMap.Notes, noteRecord{
				Key:       key,
				TicketID:  ticket.ID,
				NoteID:    noteID,
				Author:    comment.Author,
				AuthorID:  authorID,
				CreatedAt: comment.Time,
				Target:    target,
			})
			existing[key] = noteID
			if err := saveNoteMapping(notesPath, noteMap); err != nil {
				result.fail(err)
				return result, err
			}
			result.Completed++
		}
	}

	warnUnresolvedChangesets(refs)
	return result, nil
}

// sameComment returns the record of a comment whose text has changed since it
// was imported. Ticket, time and author identify a comment in Trac.
func (m *noteMapping) sameComment(ticketID int64, at time.Time, author string) *noteRecord {
	for i := range m.Notes {
		r := &m.Notes[i]
		if r.TicketID == ticketID && r.CreatedAt.Equal(at) && r.Author == author {
			return r
		}
	}
	return nil
}

// storedNotes reads an issue's notes from GitLab once, when first needed.
type storedNotes struct {
	client    *gitlab.Client
	projectID any
	issueIID  int64
	loaded    bool
	notes     []*gitlab.Note
	// attachmentURL finds the uploaded attachments of the issue's ticket.
	attachmentURL func(name string) (string, bool)
}

func (s *storedNotes) load() error {
	if s.loaded {
		return nil
	}
	notes, err := s.client.ListIssueNotes(s.projectID, s.issueIID)
	if err != nil {
		return fmt.Errorf("list notes of issue %d: %w", s.issueIID, err)
	}
	s.notes, s.loaded = notes, true
	return nil
}

// rewriteRefs rewrites the ticket and attachment references of an imported
// comment that are still text in GitLab: an older version left them, or the
// attachment was not uploaded. body is the comment as exported. A note whose
// text is not the imported one was edited in GitLab and stays as it is.
func (s *storedNotes) rewriteRefs(refs *references.Refs, noteID int64, body string, dryRun bool) error {
	want, _ := ticketText(refs, body, s.attachmentURL)
	if want == escapeQuickActions(refs.Rewrite(body)) && refs.RewriteTickets(body) == body {
		return nil
	}
	if err := s.load(); err != nil {
		return err
	}
	for _, note := range s.notes {
		if note.ID != noteID {
			continue
		}
		text, footer, found := strings.Cut(note.Body, noteFooterMark)
		if found {
			footer = noteFooterMark + footer
		}
		updated, _ := resolveAttachmentRefs(refs.RewriteTickets(text), s.attachmentURL)
		if updated == text || !sameNoteText(updated, want) {
			return nil
		}
		if dryRun {
			slog.Info("dry-run: would update references in note", "ticket", s.issueIID, "note", noteID)
			return nil
		}
		return s.client.UpdateIssueNote(s.projectID, s.issueIID, noteID, updated+footer)
	}
	return nil
}

// find returns the ID of a note with that time and one of the texts, or 0. Its
// attachment references may still be text.
func (s *storedNotes) find(at time.Time, bodies ...string) (int64, error) {
	if err := s.load(); err != nil {
		return 0, err
	}
	for _, note := range s.notes {
		if note.System || note.CreatedAt == nil || note.CreatedAt.Sub(at).Abs() >= time.Second {
			continue
		}
		text, _ := resolveAttachmentRefs(note.Body, s.attachmentURL)
		for _, body := range bodies {
			if sameNoteText(text, body) {
				return note.ID, nil
			}
		}
	}
	return 0, nil
}

// ticketText is the text of an exported description or comment as the import
// writes it, with the attachment references it keeps.
func ticketText(refs *references.Refs, text string, attachmentURL func(string) (string, bool)) (string, []string) {
	return resolveAttachmentRefs(escapeQuickActions(refs.Rewrite(text)), attachmentURL)
}

func sameNoteText(a, b string) bool {
	clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return clean(a) == clean(b)
}

func ResolveAuthor(users *identity.Mapping, resolver *identity.Resolver, author string) int64 {
	user, ok := users.Resolve(author)
	if !ok {
		slog.Warn("Unmapped note author", "author", author)
		return 0
	}
	if !user.Resolved() {
		slog.Warn("Unresolved note author", "author", author, "key", user.Key)
		return 0
	}
	id, err := resolver.Resolve(user.GitLab)
	if err != nil {
		slog.Warn("Failed to resolve GitLab user", "author", author, "gitlab", user.GitLab, "error", err)
		return 0
	}
	return id
}

func IsChangesetComment(body string) bool {
	body = strings.TrimSpace(body)
	return strings.HasPrefix(body, "In [changeset:") ||
		strings.Contains(body, "#!CommitTicketReference") ||
		strings.Contains(body, `class="changeset"`)
}

// CommentBody returns the text of a Trac changelog comment entry. Trac puts the
// comment number in OldValue and the text in NewValue; an entry with no text is
// a field-change marker (e.g. "Description: modified"), not a comment.
func CommentBody(c trac.ChangeLogEntry) (string, bool) {
	if c.NewValue == nil {
		return "", false
	}
	body := strings.TrimSpace(*c.NewValue)
	if body == "" || IsChangesetComment(body) {
		return "", false
	}
	return body, true
}

// skippedContent reports whether a comment entry carries text we deliberately
// do not migrate: an auto-generated changeset reference.
func skippedContent(c trac.ChangeLogEntry) bool {
	return c.NewValue != nil && strings.TrimSpace(*c.NewValue) != "" && IsChangesetComment(*c.NewValue)
}

func noteKey(ticketID int64, createdAt time.Time, author, body string) string {
	sum := sha256.Sum256([]byte(body))
	return fmt.Sprintf("%d|%s|%s|%s", ticketID, createdAt.UTC().Format(time.RFC3339Nano), author, hex.EncodeToString(sum[:8]))
}

func loadNoteMapping(path string) (*noteMapping, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &noteMapping{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read note mapping %q: %w", path, err)
	}
	var mapping noteMapping
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("parse note mapping %q: %w", path, err)
	}
	return &mapping, nil
}

func saveNoteMapping(path string, mapping *noteMapping) error {
	data, err := json.MarshalIndent(noteMapping{Notes: slices.Concat(mapping.others, mapping.Notes)}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode note mapping: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create note mapping directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write note mapping: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace note mapping: %w", err)
	}
	return nil
}
