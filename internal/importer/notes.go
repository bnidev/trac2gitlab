package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	// Number is the Trac comment number. Older versions did not record it, and
	// some comments have none.
	Number string `json:"number,omitempty"`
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
	// They could also record one note for two comments, of which it holds one.
	seen := map[int64]bool{0: true}
	m.Notes = slices.DeleteFunc(m.Notes, func(r noteRecord) bool {
		repeated := seen[r.NoteID]
		seen[r.NoteID] = true
		return repeated
	})
}

func ImportNotes(client *gitlab.Client, cfg *config.Config) (Result, error) {
	var result Result

	refs, err := LoadReferences(cfg)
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
	byTicket := noteMap.byTicket()
	recorded := make(map[int64]bool, len(noteMap.Notes)) // note IDs
	for _, record := range noteMap.Notes {
		recorded[record.NoteID] = true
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
	ticketRecords := make([]map[int]int, 0, len(tickets))
	for _, data := range tickets {
		var ticket ticketWithComments
		if err := json.Unmarshal(data, &ticket); err != nil {
			return result, fmt.Errorf("parse ticket: %w", err)
		}
		records := noteMap.recordsOf(ticket.ID, ticket.Comments, byTicket[ticket.ID])
		parsed, ticketRecords = append(parsed, ticket), append(ticketRecords, records)
		plan := planNotes(refs, ticket.Comments, records)
		result.Total += len(plan.imported)
		result.Skipped += plan.leftOut
	}
	result.SkipReason = LeftOutText(cfg, result.Skipped)

	done := 0
	for t, ticket := range parsed {
		attachmentURL := ticketAttachmentURL(ticket.ID, uploads.index)
		stored := storedNotes{client: client, projectID: project.ID, issueIID: ticket.ID, loaded: !hasNotes[ticket.ID], attachmentURL: attachmentURL}
		records := ticketRecords[t]
		for _, i := range planNotes(refs, ticket.Comments, records).imported {
			comment := ticket.Comments[i]
			cfg.ReportProgress(done, result.Total)
			done++
			body, ok, _ := CommentBody(refs, comment)
			if !ok {
				// Imported when the mapping still had its commit. The note stays.
				result.Completed++
				continue
			}

			key := noteKey(ticket.ID, comment.Time, comment.Author, body)
			index, known := records[i]
			imported := known && noteMap.Notes[index].Key == key
			// An imported comment needs its author only when it has a footer that
			// may be wrong: the author is mapped now, or the lookup failed before.
			authorID := int64(0)
			if !imported || noteMap.Notes[index].AuthorID == 0 && isMapped(users, comment.Author) {
				if authorID, err = ResolveAuthor(users, resolver, comment.Author); err != nil {
					err = fmt.Errorf("comment %d of ticket %d: %w", i+1, ticket.ID, err)
					result.fail(err)
					slog.Error("Skipping note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
			}
			footer := fmt.Sprintf(noteFooterMark+"%s at %s_", comment.Author, comment.Time.Format(time.RFC3339))
			wrongFooter := "" // what a note of this comment must not have
			if authorID != 0 {
				wrongFooter = footer
			}

			if cfg.ImportOptions.ImportAttachments && !cfg.DryRun {
				if err := uploads.uploadReferenced(ticket.ID, ticket.Attachments, body); err != nil {
					result.fail(err)
					return result, err
				}
			}

			if imported {
				removed, err := stored.refresh(refs, noteMap.Notes[index].NoteID, body, wrongFooter, cfg.DryRun)
				if err != nil {
					result.fail(err)
					slog.Error("Failed to update note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
				if removed {
					noteMap.Notes[index].AuthorID = authorID
					if err := saveNoteMapping(notesPath, noteMap); err != nil {
						result.fail(err)
						return result, err
					}
				}
				result.Completed++
				continue
			}
			if cfg.DryRun {
				action := "create"
				if known {
					action = "update"
				}
				slog.Info("dry-run: would "+action+" note", "ticket", ticket.ID, "index", i)
				result.Completed++
				continue
			}

			exported := body
			body, _ = ticketText(refs, body, attachmentURL)
			plain := body
			if authorID == 0 {
				body += footer
			}

			// Imported before with other text, for example converted by an older
			// version: change that note instead of adding a second one.
			if known {
				record := &noteMap.Notes[index]
				if err := client.UpdateIssueNote(project.ID, ticket.ID, record.NoteID, body); err != nil {
					result.fail(err)
					slog.Error("Failed to update note", "ticket", ticket.ID, "index", i, "errorMsg", err)
					continue
				}
				record.Key, record.AuthorID, record.Number = key, authorID, commentNumber(comment)
				if err := saveNoteMapping(notesPath, noteMap); err != nil {
					result.fail(err)
					return result, err
				}
				result.Completed++
				continue
			}

			// A run that died, or lost GitLab's answer, can leave a note that was
			// never recorded. Take it over instead of creating it again.
			noteID, err := stored.find(comment.Time, recorded, plain, plain+footer)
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
			} else if _, err := stored.refresh(refs, noteID, exported, wrongFooter, false); err != nil {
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
				Number:    commentNumber(comment),
			})
			recorded[noteID] = true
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

// byTicket returns the indexes of the records of each ticket.
func (m *noteMapping) byTicket() map[int64][]int {
	indexes := make(map[int64][]int)
	for i, record := range m.Notes {
		indexes[record.TicketID] = append(indexes[record.TicketID], i)
	}
	return indexes
}

// recordsOf finds the record of each imported comment of a ticket, also when
// its text has changed since. candidates are the indexes of the ticket's
// records. The result maps indexes in comments to indexes in m.Notes; no record
// is used twice.
//
// Trac reports times to the second, so ticket, time and author can be the same
// for several comments, even with the same text. The comment number tells them
// apart, but attachment descriptions and old comments have none, and Trac does
// not guarantee that it is unique. So the surest matches choose first. The
// versions that did not record the number imported no changeset comments, so a
// numbered one never takes a record without a number.
func (m *noteMapping) recordsOf(ticketID int64, comments []trac.ChangeLogEntry, candidates []int) map[int]int {
	found := make(map[int]int, len(candidates))
	used := make(map[int]bool, len(candidates))
	passes := []func(r noteRecord, key, number string) bool{
		func(r noteRecord, key, number string) bool { return r.Key == key && r.Number == number },
		func(r noteRecord, _, number string) bool { return r.Number == number && number != "" },
		func(r noteRecord, key, _ string) bool { return r.Key == key },
		func(r noteRecord, _, _ string) bool { return r.Number == "" },
	}
	for pass, matches := range passes {
		for i, comment := range comments {
			if len(used) == len(candidates) {
				return found
			}
			body, ok := commentText(comment)
			if _, done := found[i]; done || !ok || comment.Time.IsZero() {
				continue
			}
			key, number := noteKey(ticketID, comment.Time, comment.Author, body), commentNumber(comment)
			if pass == len(passes)-1 && number != "" && IsChangesetComment(body) {
				continue
			}
			for _, index := range candidates {
				r := m.Notes[index]
				if !used[index] && r.CreatedAt.Equal(comment.Time) && r.Author == comment.Author && matches(r, key, number) {
					found[i], used[index] = index, true
					break
				}
			}
		}
	}
	return found
}

// notePlan is what the import does with the comments of a ticket.
type notePlan struct {
	imported []int // indexes of the comments that get a note, or have one
	leftOut  int   // changeset comments without a Git commit
}

// planNotes applies the rule of CommentBody. A changeset comment that has a note
// counts as imported, also when the mapping no longer has its commit.
func planNotes(refs *references.Refs, comments []trac.ChangeLogEntry, records map[int]int) notePlan {
	var plan notePlan
	for i, comment := range comments {
		if comment.Time.IsZero() {
			continue
		}
		_, known := records[i]
		_, ok, leftOut := CommentBody(refs, comment)
		switch {
		case ok || leftOut && known:
			plan.imported = append(plan.imported, i)
		case leftOut:
			plan.leftOut++
		}
	}
	return plan
}

// NoteCheck compares the comments of the export with the recorded notes.
type NoteCheck struct {
	Expected int
	// Missing describes the comments without a recorded note.
	Missing []string
	// LeftOut is the number of changeset comments the import leaves out.
	LeftOut int
}

// CheckNotes checks which comments have a note in the target project.
func CheckNotes(cfg *config.Config, target string, tickets []IssueRaw) (NoteCheck, error) {
	var check NoteCheck
	refs, err := LoadReferences(cfg)
	if err != nil {
		return check, err
	}
	noteMap, err := loadNoteMapping(filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json"))
	if err != nil {
		return check, err
	}
	noteMap.forTarget(target)
	byTicket := noteMap.byTicket()
	for _, ticket := range tickets {
		id := int64(ticket.ID)
		records := noteMap.recordsOf(id, ticket.Comments, byTicket[id])
		plan := planNotes(refs, ticket.Comments, records)
		check.Expected += len(plan.imported)
		check.LeftOut += plan.leftOut
		for _, i := range plan.imported {
			if _, found := records[i]; found {
				continue
			}
			comment, name := ticket.Comments[i], "comment"
			if number := commentNumber(comment); number != "" {
				name += " " + number
			}
			check.Missing = append(check.Missing, fmt.Sprintf("%s by %s at %s on issue #%d", name, comment.Author, comment.Time.UTC().Format(time.RFC3339), id))
		}
	}
	return check, nil
}

// commentNumber returns the Trac number of a comment, or "".
func commentNumber(c trac.ChangeLogEntry) string {
	if c.OldValue == nil {
		return ""
	}
	return trac.CommentNumber(strings.TrimSpace(*c.OldValue))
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

// refresh rewrites the ticket and attachment references of an imported comment
// that are still text in GitLab: an older version left them, or the attachment
// was not uploaded. It also removes wrongFooter, if set: the author footer of a
// comment whose author has a GitLab user. footerGone reports that the note is
// the imported one and does not have that footer (any more). body is the comment
// as exported. A note whose text is not the imported one was edited in GitLab
// and stays as it is.
func (s *storedNotes) refresh(refs *references.Refs, noteID int64, body, wrongFooter string, dryRun bool) (footerGone bool, err error) {
	want, _ := ticketText(refs, body, s.attachmentURL)
	if wrongFooter == "" && want == escapeQuickActions(refs.Rewrite(body)) && refs.RewriteTickets(body) == body {
		return false, nil
	}
	if err := s.load(); err != nil {
		return false, err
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
		if !sameNoteText(updated, want) {
			return false, nil
		}
		if wrongFooter != "" && footer == wrongFooter {
			footer = ""
		}
		footerGone = wrongFooter != "" && footer == ""
		if updated+footer == note.Body {
			return footerGone && !dryRun, nil
		}
		if dryRun {
			slog.Info("dry-run: would update the references or author footer of a note", "ticket", s.issueIID, "note", noteID)
			return false, nil
		}
		return footerGone, s.client.UpdateIssueNote(s.projectID, s.issueIID, noteID, updated+footer)
	}
	return false, nil
}

// find returns the ID of a note with that time and one of the texts, or 0. Its
// attachment references may still be text. A recorded note belongs to another
// comment.
func (s *storedNotes) find(at time.Time, recorded map[int64]bool, bodies ...string) (int64, error) {
	if err := s.load(); err != nil {
		return 0, err
	}
	for _, note := range s.notes {
		if note.System || recorded[note.ID] || note.CreatedAt == nil || note.CreatedAt.Sub(at).Abs() >= time.Second {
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

// isMapped reports whether the author has a GitLab username in the mapping.
func isMapped(users *identity.Mapping, author string) bool {
	user, ok := users.Resolve(author)
	return ok && user.Resolved()
}

// ResolveAuthor returns the GitLab user ID of a Trac author, or 0 when the
// author has none: not mapped, marked unresolved, or mapped to a name GitLab
// does not know. An error means that GitLab did not answer, so it is unknown
// whether there is a user; never treat that as an author without one.
func ResolveAuthor(users *identity.Mapping, resolver *identity.Resolver, author string) (int64, error) {
	user, ok := users.Resolve(author)
	if !ok {
		slog.Warn("Unmapped note author", "author", author)
		return 0, nil
	}
	if !user.Resolved() {
		slog.Warn("Unresolved note author", "author", author, "key", user.Key)
		return 0, nil
	}
	id, err := resolver.Resolve(user.GitLab)
	if errors.Is(err, gitlab.ErrUserNotFound) {
		slog.Warn("Failed to resolve GitLab user", "author", author, "gitlab", user.GitLab, "error", err)
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("look up GitLab user %q of the Trac author %q: %w", user.GitLab, author, err)
	}
	return id, nil
}

// IsChangesetComment reports whether Trac's commit updater wrote the comment: it
// adds one to each ticket that a commit message names. The second mark is only
// in the data of older exports.
func IsChangesetComment(body string) bool {
	body = strings.TrimSpace(body)
	return strings.HasPrefix(body, "In [changeset:") ||
		strings.Contains(body, "#!CommitTicketReference") ||
		strings.Contains(body, `class="changeset"`)
}

// commentText returns the text of a Trac changelog comment entry. Trac puts the
// comment number in OldValue and the text in NewValue; an entry with no text is
// a field-change marker (e.g. "Description: modified"), not a comment.
func commentText(c trac.ChangeLogEntry) (string, bool) {
	if c.NewValue == nil {
		return "", false
	}
	body := strings.TrimSpace(*c.NewValue)
	if strings.HasPrefix(body, "In [changeset:") {
		body = strings.TrimSpace(utils.UnwrapCommitBlock(body))
	}
	return body, body != ""
}

// CommentBody returns the text of a comment and whether the import writes it. A
// changeset comment is only imported when the mapping has its Git commit;
// otherwise leftOut is set. Everything that counts comments or looks at their
// authors uses this rule.
func CommentBody(refs *references.Refs, c trac.ChangeLogEntry) (body string, ok, leftOut bool) {
	body, ok = commentText(c)
	if ok && IsChangesetComment(body) && !refs.HasCommit(body) {
		return "", false, true
	}
	return body, ok, false
}

// LeftOutText says how many changeset comments are not imported and why, or "".
func LeftOutText(cfg *config.Config, n int) string {
	if n == 0 {
		return ""
	}
	comments, reason := "changeset comments", "no Git commit in the mapping"
	if n == 1 {
		comments = "changeset comment"
	}
	if !cfg.References.Enabled {
		reason = "references.enabled is false"
	}
	return fmt.Sprintf("%d %s not imported: %s", n, comments, reason)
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
