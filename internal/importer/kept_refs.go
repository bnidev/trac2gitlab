package importer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// LoadWarnings returns the export's conversion warnings together with the
// references the importer keeps as Trac text, sorted. found is false when the
// export has no conversion warnings file. Warnings of excluded wiki pages are
// left out here only: the file keeps them for when a page is no longer excluded.
func LoadWarnings(cfg *config.Config) (warnings []trac.ConversionWarning, found bool, err error) {
	warnings, found, err = exporter.LoadConversionWarnings(cfg.ExportOptions.ExportDir)
	if err != nil {
		return nil, found, err
	}
	kept, err := KeptReferences(cfg)
	if err != nil {
		return nil, found, err
	}
	pages, err := CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		return nil, found, err
	}
	warnings = slices.DeleteFunc(warnings, func(w trac.ConversionWarning) bool {
		if w.Page == "" {
			return false // a ticket or comment
		}
		// Without its metadata file, a page has no known author but still a name.
		return cfg.ExportOptions.WikiExcluded(w.Page, pages[w.Page].Meta.Author)
	})
	return exporter.SortWarnings(append(warnings, kept...)), found, nil
}

const noWikiPage = references.NoWikiPage

var reMacroLink = regexp.MustCompile(`^\[\[(\w+)\]\] changed to a page link`)

// KeptReferences lists the references in the exported tickets, comments and
// wiki pages that the importer cannot resolve and leaves as Trac text. It
// applies the importer's own rules to data/ and the mappings, as if every
// attachment were uploaded: a failed upload is an error of its phase. Nothing
// is stored, so the list is the same for a dry-run, a real run, a resumed run
// and any target, and always fits the current export and mappings. A macro that
// the export already reported as changed to a page link is left out.
func KeptReferences(cfg *config.Config) ([]trac.ConversionWarning, error) {
	kept, _, err := checkReferences(cfg)
	return kept, err
}

// LinkedCommits returns the Git commits that the imported text links to, sorted.
func LinkedCommits(cfg *config.Config) ([]string, error) {
	_, refs, err := checkReferences(cfg)
	if err != nil {
		return nil, err
	}
	return refs.LinkedCommits(), nil
}

// checkReferences rewrites the references of all exported text that is imported.
// It returns those that stay as Trac text, and refs, which knows the others.
func checkReferences(cfg *config.Config) ([]trac.ConversionWarning, *references.Refs, error) {
	refs, err := LoadReferences(cfg)
	if err != nil {
		return nil, nil, err
	}
	exported, _, err := exporter.LoadConversionWarnings(cfg.ExportOptions.ExportDir)
	if err != nil {
		return nil, nil, err
	}
	reported := map[trac.ConversionWarning]bool{}
	for _, w := range exported {
		if m := reMacroLink.FindStringSubmatch(w.Message); m != nil {
			w.Message = fmt.Sprintf("[%s](%s.md) kept: %s", m[1], m[1], noWikiPage)
			reported[w] = true
		}
	}
	var warnings []trac.ConversionWarning
	add := func(where trac.ConversionWarning, exported, text string, attachments []string, noAttachment string) {
		var messages []string
		for _, link := range refs.KeptLinks(exported) {
			messages = append(messages, link.Target+" kept: "+link.Reason)
			text = strings.ReplaceAll(text, link.Start(), "") // reported once
		}
		messages = append(messages, keptReferences(text, cfg.References.Enabled, refs.ListChanged)...)
		for _, ref := range attachments {
			messages = append(messages, ref+" kept: "+noAttachment)
		}
		for _, message := range messages {
			where.Message = message
			if !reported[where] {
				warnings = append(warnings, where)
			}
		}
	}

	ticketsDir := filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
	var tickets [][]byte
	if _, err := os.Stat(ticketsDir); err == nil {
		if tickets, err = utils.ReadFilesFromDir(ticketsDir, ".json", os.Stderr); err != nil {
			return nil, nil, fmt.Errorf("read tickets: %w", err)
		}
	}
	for _, data := range tickets {
		var ticket IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			return nil, nil, fmt.Errorf("parse ticket: %w", err)
		}
		id := int64(ticket.ID)
		uploaded := map[string]attachmentRecord{}
		if cfg.ImportOptions.ImportAttachments {
			for _, a := range ticket.Attachments {
				uploaded[attachmentKey(id, a.Filename)] = attachmentRecord{URL: "upload"}
			}
		}
		const noAttachment = "it matches no uploaded attachment of this ticket"
		text, kept := ticketText(refs, ticket.Attributes.Description, ticketAttachmentURL(id, uploaded))
		add(trac.ConversionWarning{Ticket: id, Field: trac.FieldDescription}, ticket.Attributes.Description, text, kept, noAttachment)

		for _, comment := range ticket.Comments {
			body, ok, _ := CommentBody(refs, comment)
			if !ok || comment.Time.IsZero() {
				continue
			}
			where := trac.ConversionWarning{Ticket: id, Field: trac.FieldComment}
			if comment.OldValue != nil {
				where.Comment = trac.CommentNumber(*comment.OldValue)
			}
			text, kept := ticketText(refs, body, ticketAttachmentURL(id, uploaded))
			add(where, body, text, kept, noAttachment)
		}
	}

	pages, err := CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		return nil, nil, err
	}
	uploaded := map[string]wikiAttachmentRecord{}
	for name, page := range pages {
		if cfg.ExportOptions.WikiExcluded(name, page.Meta.Author) {
			delete(pages, name)
			continue
		}
		for _, a := range page.Meta.Attachments {
			uploaded[wikiAttachmentKey(name, a.Filename)] = wikiAttachmentRecord{URL: "upload"}
		}
	}
	for name, page := range pages {
		content, err := os.ReadFile(page.ContentPath)
		if err != nil {
			return nil, nil, fmt.Errorf("read wiki page %q: %w", name, err)
		}
		text, kept := resolveWikiAttachmentRefs(string(content), name, uploaded)
		add(trac.ConversionWarning{Page: name, Version: page.Meta.Version, Field: trac.FieldPage}, string(content), refs.Rewrite(text), kept, "it matches no uploaded attachment of this page")
	}
	return exporter.SortWarnings(warnings), refs, nil
}

// reKeptRef finds Trac references in imported text. Macros (the export reports
// those), attachment references (resolveAttachmentRefs reports those), link
// targets and URLs match without a group, so nothing inside them is taken for a
// reference. A leading ! escapes in Trac.
var reKeptRef = regexp.MustCompile(`\[\[[\w/+.-]+\??\(.*?\)\]\]|\]\([^)\n]*\)|https?://\S+|&#\d+` +
	`|\b(?:raw-)?attachment:(?:"[^"\n]+"[^\s\])|]*|[^\s\])|"]+)` +
	`|(?i:(!?\bchangeset:"?[0-9a-f]+[^\s\])|]*)` +
	`|(!?\b(?:comment:\w+:)?ticket:\\?#?\d+` + references.TicketList + `(?:` + references.TicketSuffix + `)?)` +
	`|\B(#\d+` + references.TicketList + `)` +
	`|(!?\b(?:comment:\w+:)?ticket:#?\d+(?:\w|:\S)[^\s\])|]*)` +
	`|(!?\b(?:comment:\w+:)?ticket:#?\d+(?:` + references.TicketSuffix + `)?|\B#\d+#comment:\d+)` +
	`|(!?\bwiki:[^\s\])|]+)` +
	`|(!?` + references.Prefixed + `)` +
	`|\[((?:comment:\w+:)?ticket:#?\d+[#?][^\s\[\]]*))`)

// keptReferences returns a message for each ticket, changeset and wiki reference
// still in the text the import writes. Code and escaped links are left out. tracLinks is false when
// the project turned the reference rewrite off: they then stay on purpose.
// #1-3 is only reported if listChanged: otherwise its numbers are still right.
func keptReferences(text string, tracLinks bool, listChanged func(string) bool) []string {
	if !tracLinks {
		return nil
	}
	const listReason = "it names several tickets, and the ticket mapping changes the number of at least one"
	var messages []string
	reasons := []string{
		"no commit for it in the changeset mapping",
		"it names several tickets, and only single tickets become links",
		listReason,
		"it is not a plain ticket number",
		"not in the ticket mapping",
		noWikiPage,
		references.NoPrefix,
		"not in the ticket mapping",
	}
	utils.OutsideEscapes(text, func(text string) string {
		for _, link := range references.WikiLinks(text) {
			messages = append(messages, link+" kept: "+noWikiPage)
		}
		for _, m := range reKeptRef.FindAllStringSubmatch(text, -1) {
			for i, reason := range reasons {
				ref := strings.TrimRight(m[i+1], ".,;:!?")
				if ref == "" || ref[0] == '!' || reason == listReason && !listChanged(ref) {
					continue
				}
				ref = strings.Replace(ref, `\#`, "#", 1) // added by the import
				messages = append(messages, ref+" kept: "+reason)
			}
		}
		return text
	})
	return messages
}
