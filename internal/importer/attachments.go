package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// reAttachmentRef finds Trac's attachment references in Markdown text, with an
// optional ! that escapes them. Links, URLs and other macros match without a
// group, so nothing inside them is taken for a reference.
var reAttachmentRef = regexp.MustCompile(
	// [[Image(file)]] or [[Image(file, width)]]: the macro and its file.
	`!?(\[\[Image\(\s*([^,)]+?)\s*(?:,[^)]*)?\)\]\])` +
		// [[attachment:file|label]], which the export writes as
		// [label](attachment:file.md): the label and the reference.
		`|!?\[([^\[\]\n]+)\]\(((?:raw-)?attachment:(?:` + quotedFile + `|[^)\n]+?))\.md\)` +
		`|\[[^\[\]\n]*\]\([^)\n]*\)|https?://\S+|\[\[[\w/+.-]+\??\(.*?\)\]\]` +
		// [attachment:file label]: the reference and the label.
		`|!?\[((?:raw-)?attachment:(?:` + quotedFile + `|[^\s\]"]+))(?:[ \t]+([^\[\]\n]*))?\]` +
		// attachment:file. As in Trac, the name ends at a space and does not
		// include punctuation after it.
		`|!?\b((?:raw-)?attachment:(?:` + quotedFile + `|[^\s|<>"\x01]*[\p{L}\p{N}=/]))`)

// quotedFile is "file", or "file":ticket:3 for a file of another object.
const quotedFile = `"[^"\n]+"(?::\w+:[^\s\])|"<>]*[\p{L}\p{N}])?`

type ticketWithAttachments struct {
	ID          int64             `json:"ID"`
	TimeChanged string            `json:"TimeChanged"`
	Attachments []trac.Attachment `json:"Attachments"`
}

type attachmentRecord struct {
	TicketID int64  `json:"ticket_id"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	Target   string `json:"target,omitempty"`
}

type attachmentMapping struct {
	Attachments []attachmentRecord `json:"attachments"`
	others      []attachmentRecord // see noteMapping.others
}

func (m *attachmentMapping) forTarget(target string) {
	m.Attachments, m.others = SplitByTarget(m.Attachments, target, func(r attachmentRecord) string { return r.Target })
}

func ImportAttachments(client *gitlab.Client, cfg *config.Config) (Result, error) {
	var result Result

	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return result, err
	}

	uploads, err := loadTicketUploads(client, cfg, project.ID, TargetKey(project))
	if err != nil {
		return result, err
	}

	tickets, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return result, fmt.Errorf("read tickets: %w", err)
	}

	parsed := make([]ticketWithAttachments, 0, len(tickets))
	for _, data := range tickets {
		var ticket ticketWithAttachments
		if err := json.Unmarshal(data, &ticket); err != nil {
			return result, fmt.Errorf("parse ticket: %w", err)
		}
		parsed = append(parsed, ticket)
		result.Total += len(ticket.Attachments)
	}

	done := 0
	for _, ticket := range parsed {
		for _, attachment := range ticket.Attachments {
			cfg.ReportProgress(done, result.Total)
			done++
			if _, ok := uploads.index[attachmentKey(ticket.ID, attachment.Filename)]; ok {
				result.Completed++
				continue
			}
			if cfg.DryRun {
				slog.Info("dry-run: would upload attachment", "ticket", ticket.ID, "filename", attachment.Filename)
				result.Completed++
				continue
			}

			if err := uploads.upload(ticket.ID, attachment.Filename); err != nil {
				result.fail(err)
				if errors.Is(err, errSaveUpload) {
					return result, err
				}
				slog.Error("Skipping attachment", "ticket", ticket.ID, "filename", attachment.Filename, "errorMsg", err)
				continue
			}
			result.Completed++
		}

		if len(ticket.Attachments) == 0 {
			continue
		}
		if cfg.DryRun {
			slog.Info("dry-run: would link attachments", "ticket", ticket.ID)
			continue
		}

		issue, err := client.GetIssue(project.ID, ticket.ID)
		if err != nil {
			result.fail(err)
			slog.Error("Skipping attachment links", "ticket", ticket.ID, "errorMsg", err)
			continue
		}
		description := linkAttachments(issue.Description, ticket, uploads.index)
		if description == issue.Description {
			continue
		}

		changedAt, err := time.Parse(time.RFC3339, ticket.TimeChanged)
		if err != nil {
			result.fail(err)
			slog.Error("Skipping attachment links", "ticket", ticket.ID, "errorMsg", err)
			continue
		}
		if _, err := client.UpdateIssue(project.ID, ticket.ID, &gitlab.UpdateIssueOptions{
			Description: &description,
			UpdatedAt:   &changedAt,
		}); err != nil {
			result.fail(err)
			slog.Error("Failed to link attachments", "ticket", ticket.ID, "errorMsg", err)
			continue
		}
	}

	return result, nil
}

// ticketUploads are the ticket attachments uploaded to the target project.
type ticketUploads struct {
	client      *gitlab.Client
	projectID   int64
	target      string
	dir         string // the exported attachments, by ticket
	mappingPath string
	mapping     *attachmentMapping
	index       map[string]attachmentRecord
}

// errSaveUpload stops a run: an upload that is not recorded is done again.
var errSaveUpload = errors.New("record upload")

func loadTicketUploads(client *gitlab.Client, cfg *config.Config, projectID int64, target string) (*ticketUploads, error) {
	u := &ticketUploads{
		client:      client,
		projectID:   projectID,
		target:      target,
		dir:         filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "attachments"),
		mappingPath: filepath.Join(cfg.ExportOptions.ExportDir, "trac-attachments.json"),
	}
	var err error
	if u.mapping, err = loadAttachmentMapping(u.mappingPath); err != nil {
		return nil, err
	}
	u.mapping.forTarget(u.target)
	u.index = u.mapping.index()
	return u, nil
}

// upload uploads one attachment and records it at once, so no run repeats it.
func (u *ticketUploads) upload(ticketID int64, name string) error {
	filename := filepath.Base(name)
	file, err := os.Open(filepath.Join(u.dir, fmt.Sprintf("%d", ticketID), filename))
	if err != nil {
		return err
	}
	uploaded, err := u.client.UploadProjectMarkdown(u.projectID, file, filename)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("upload attachment %q of ticket %d: %w", name, ticketID, err)
	}
	record := attachmentRecord{
		TicketID: ticketID,
		Filename: name,
		URL:      uploaded.URL,
		Markdown: uploaded.Markdown,
		Target:   u.target,
	}
	u.mapping.Attachments = append(u.mapping.Attachments, record)
	u.index[attachmentKey(ticketID, name)] = record
	if err := saveAttachmentMapping(u.mappingPath, u.mapping); err != nil {
		return fmt.Errorf("%w: %w", errSaveUpload, err)
	}
	return nil
}

// uploadReferenced uploads the attachments that text refers to and that are not
// uploaded yet, so a comment can link them from the start. A failed upload is
// only logged: the attachments phase tries it again and reports it.
func (u *ticketUploads) uploadReferenced(ticketID int64, attachments []trac.Attachment, text string) error {
	var fatal error
	resolveAttachmentRefs(text, func(name string) (string, bool) {
		name = ownFile(name, "ticket", fmt.Sprintf("%d", ticketID))
		_, done := u.index[attachmentKey(ticketID, name)]
		exported := slices.ContainsFunc(attachments, func(a trac.Attachment) bool { return a.Filename == name })
		if fatal != nil || done || !exported {
			return "", false
		}
		if err := u.upload(ticketID, name); errors.Is(err, errSaveUpload) {
			fatal = err
		} else if err != nil {
			slog.Warn("Attachment not linked in a comment yet", "ticket", ticketID, "filename", name, "errorMsg", err)
		}
		return "", false
	})
	return fatal
}

func attachmentKey(ticketID int64, filename string) string {
	return fmt.Sprintf("%d|%s", ticketID, filename)
}

const attachmentsHeading = "\n\n## Attachments\n\n"

// linkAttachments links the ticket's uploaded attachments in its description:
// where the text refers to them, and otherwise in a section at the end. What is
// already linked stays as it is, so a rerun changes nothing. A file that is
// only named in code is not linked there, so the section lists it.
func linkAttachments(description string, ticket ticketWithAttachments, index map[string]attachmentRecord) string {
	skip := make(map[string]bool)
	description, _ = resolveAttachmentRefs(description, ticketAttachmentURL(ticket.ID, index))
	for _, attachment := range ticket.Attachments {
		if url := index[attachmentKey(ticket.ID, attachment.Filename)].URL; url != "" && strings.Contains(description, url) {
			skip[attachment.Filename] = true
		}
	}
	section := attachmentSection(ticket, index, skip)
	if section != "" && strings.Contains(description, attachmentsHeading) {
		return description + "\n" + strings.TrimPrefix(section, attachmentsHeading)
	}
	return description + section
}

// loadAttachmentIndex returns what is already uploaded to the target, by key.
func loadAttachmentIndex(cfg *config.Config, target string) (map[string]attachmentRecord, error) {
	mapping, err := loadAttachmentMapping(filepath.Join(cfg.ExportOptions.ExportDir, "trac-attachments.json"))
	if err != nil {
		return nil, err
	}
	mapping.forTarget(target)
	return mapping.index(), nil
}

func (m *attachmentMapping) index() map[string]attachmentRecord {
	index := make(map[string]attachmentRecord, len(m.Attachments))
	for _, record := range m.Attachments {
		index[attachmentKey(record.TicketID, record.Filename)] = record
	}
	return index
}

// resolveAttachmentRefs rewrites Trac's attachment references (attachment:file,
// with or without quotes or a label, and [[Image(file, width)]]) to Markdown.
// Code and escaped links stay as they are. url returns the uploaded URL of an attachment by its name.
// References without an upload are left unchanged and returned, so the caller can
// report them.
func resolveAttachmentRefs(text string, url func(name string) (string, bool)) (string, []string) {
	if !strings.Contains(text, "attachment:") && !strings.Contains(text, "[[Image(") {
		return text, nil
	}
	var kept []string
	text = utils.OutsideEscapes(text, func(text string) string {
		return reAttachmentRef.ReplaceAllStringFunc(text, func(m string) string {
			sub := reAttachmentRef.FindStringSubmatch(m)
			image, name, label, ref := sub[1], sub[2], sub[3]+sub[6], sub[4]+sub[5]+sub[7]
			if m[0] == '!' || image+ref == "" {
				return m
			}
			if image == "" {
				_, name, _ = strings.Cut(strings.ReplaceAll(ref, `"`, ""), "attachment:")
			}
			u, ok := url(name)
			if !ok {
				kept = append(kept, image+ref)
				return m
			}
			if image != "" {
				return "![" + name + "](" + u + ")"
			}
			// The export repeats the reference where [[attachment:file]] has no label.
			if label = strings.TrimSpace(label); label == "" || sub[3] == ref {
				label = name
			}
			return "[" + label + "](" + u + ")"
		})
	})
	return text, kept
}

// ticketAttachmentURL looks up the uploaded attachments of one ticket.
func ticketAttachmentURL(ticketID int64, index map[string]attachmentRecord) func(string) (string, bool) {
	return func(name string) (string, bool) {
		record, ok := index[attachmentKey(ticketID, ownFile(name, "ticket", fmt.Sprintf("%d", ticketID)))]
		return record.URL, ok && record.URL != ""
	}
}

// ownFile removes the ticket or page from a reference that names the one it is
// on: file:ticket:3, or ticket:3:file in an image. A reference to another one
// keeps it, and so matches no attachment here.
func ownFile(name, realm, id string) string {
	id = realm + ":" + id
	return strings.TrimPrefix(strings.TrimSuffix(name, ":"+id), id+":")
}

func attachmentSection(ticket ticketWithAttachments, index map[string]attachmentRecord, skip map[string]bool) string {
	var lines []string
	for _, attachment := range ticket.Attachments {
		if skip[attachment.Filename] {
			continue
		}
		record, ok := index[attachmentKey(ticket.ID, attachment.Filename)]
		if !ok {
			continue
		}
		link := record.Markdown
		if link == "" {
			link = fmt.Sprintf("[%s](%s)", record.Filename, record.URL)
		}
		line := "- " + link
		var meta []string
		if attachment.Author != "" {
			meta = append(meta, "uploaded by "+attachment.Author)
		}
		if !attachment.Time.IsZero() {
			meta = append(meta, "on "+attachment.Time.Format("2006-01-02"))
		}
		if len(meta) > 0 {
			line += " — _" + strings.Join(meta, " ") + "_"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return attachmentsHeading + strings.Join(lines, "\n")
}

func loadAttachmentMapping(path string) (*attachmentMapping, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &attachmentMapping{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read attachment mapping %q: %w", path, err)
	}
	var mapping attachmentMapping
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("parse attachment mapping %q: %w", path, err)
	}
	return &mapping, nil
}

func saveAttachmentMapping(path string, mapping *attachmentMapping) error {
	data, err := json.MarshalIndent(attachmentMapping{Attachments: slices.Concat(mapping.others, mapping.Attachments)}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode attachment mapping: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create attachment mapping directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write attachment mapping: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace attachment mapping: %w", err)
	}
	return nil
}
