package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

type WikiPageFile struct {
	Meta        trac.WikiPage
	ContentPath string
	tracAuthor  *string // see LatestAuthor
}

func ImportWiki(client *gitlab.Client, cfg *config.Config) (Result, error) {
	var result Result

	refs, err := LoadReferences(cfg)
	if err != nil {
		return result, err
	}

	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return result, err
	}

	pages, err := WikiPages(cfg)
	if err != nil {
		return result, err
	}
	// Skip excluded pages here too, so a re-export that leaves stale files
	// behind still honours the current config.
	exported := pages
	pages = importedWikiPages(cfg, exported)
	for name, page := range exported {
		if _, ok := pages[name]; !ok {
			slog.Info("Skipping excluded wiki page", "page", name, "author", page.LatestAuthor())
		}
	}
	result.Total = len(pages)
	if len(pages) == 0 {
		return result, nil
	}
	if err := wikiCollisions(wikiPagesByKey(pages)); err != nil {
		return result, err
	}

	existing, err := client.ListWikis(project.ID, true)
	if err != nil {
		result.fail(err)
		return result, fmt.Errorf("list existing wiki pages: %w", err)
	}
	bySlug := wikiBySlug(existing)
	owners, err := LoadWikiOwners(cfg, TargetKey(project))
	if err != nil {
		return result, err
	}

	attachmentsPath := filepath.Join(cfg.ExportOptions.ExportDir, "trac-wiki-attachments.json")
	attachmentMap, err := loadWikiAttachmentMapping(attachmentsPath)
	if err != nil {
		return result, err
	}
	attachmentMap.forTarget(TargetKey(project))
	attachmentIndex := make(map[string]wikiAttachmentRecord, len(attachmentMap.Attachments))
	for _, record := range attachmentMap.Attachments {
		attachmentIndex[wikiAttachmentKey(record.Page, record.Filename)] = record
	}

	format := gitlab.WikiFormatMarkdown
	done := 0
	for name, page := range pages {
		cfg.ReportProgress(done, len(pages))
		done++
		content, err := os.ReadFile(page.ContentPath)
		if err != nil {
			result.fail(err)
			slog.Error("Skipping wiki page", "page", name, "errorMsg", err)
			continue
		}
		if cfg.DryRun {
			slog.Info("dry-run: would import wiki page", "page", name)
			result.Completed++
			continue
		}

		current := bySlug[WikiSlugKey(name)]
		if current != nil {
			if owner, _ := owners.Owner(current); owner != name {
				err := errors.New(takenWikiPage(name, current, owner))
				result.fail(err)
				slog.Error("Skipping wiki page", "page", name, "errorMsg", err)
				continue
			}
		}

		if err := uploadWikiAttachments(client, project.ID, cfg, name, page.Meta.Attachments, attachmentMap, attachmentIndex, attachmentsPath); err != nil {
			result.fail(err)
			slog.Error("Skipping wiki page", "page", name, "errorMsg", err)
			continue
		}
		text, kept := resolveWikiAttachmentRefs(string(content), name, attachmentIndex)
		for _, ref := range kept {
			slog.Warn("Attachment reference kept: no uploaded attachment of this page", "page", name, "reference", ref)
		}
		section := wikiAttachmentSection(name, page.Meta.Attachments, attachmentIndex, text)
		body := wikiContent(text+section, page.Meta)
		body = refs.Rewrite(body)

		// Before the page: a run cut off in between must not leave a page whose
		// source is unknown. A record without a page does no harm.
		if err := owners.set(cfg, references.Slug(name), name); err != nil {
			result.fail(err)
			return result, err
		}
		title := name
		switch {
		case current == nil:
			if _, err := client.CreateWikiPage(project.ID, &gitlab.CreateWikiPageOptions{
				Title:   &title,
				Content: &body,
				Format:  &format,
			}); err != nil {
				result.fail(err)
				slog.Error("Failed to create wiki page", "page", name, "errorMsg", err)
				continue
			}
		case current.Content != body:
			if _, err := client.EditWikiPage(project.ID, current.Slug, &gitlab.EditWikiPageOptions{
				Title:   &title,
				Content: &body,
				Format:  &format,
			}); err != nil {
				result.fail(err)
				slog.Error("Failed to update wiki page", "page", name, "errorMsg", err)
				continue
			}
		}
		result.Completed++
	}

	warnUnresolvedChangesets(refs)
	return result, nil
}

// wikiFooterMark is in the footer of every imported page with an author or date.
const wikiFooterMark = " (Trac version "

// WikiSlugKey is the key a Trac page name has in an index of GitLab slugs.
func WikiSlugKey(name string) string {
	return strings.ToLower(references.Slug(name))
}

// wikiBySlug indexes existing wiki pages by slug. GitLab humanizes the page
// title (dashes become spaces) but keeps the slug equal to the Trac page name,
// so the slug is what identifies an existing page across reruns.
func wikiBySlug(pages []*gitlab.Wiki) map[string]*gitlab.Wiki {
	bySlug := make(map[string]*gitlab.Wiki, len(pages))
	for _, page := range pages {
		bySlug[strings.ToLower(page.Slug)] = page
	}
	return bySlug
}

// collectWikiPages reads the latest version of each page from the versions that
// keep accepts. Use WikiPages, which leaves out what is gone from Trac.
func collectWikiPages(wikiDir string, keep func(trac.WikiPage) bool) (map[string]WikiPageFile, error) {
	pages := make(map[string]WikiPageFile)
	err := filepath.WalkDir(wikiDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".json") || !strings.Contains(filepath.Base(path), ".v") {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var meta trac.WikiPage
		if err := json.Unmarshal(data, &meta); err != nil {
			return fmt.Errorf("parse wiki metadata %q: %w", path, err)
		}
		if meta.Name == "" || !keep(meta) {
			return nil
		}

		current, ok := pages[meta.Name]
		if ok && current.Meta.Version >= meta.Version {
			return nil
		}
		pages[meta.Name] = WikiPageFile{
			Meta:        meta,
			ContentPath: strings.TrimSuffix(path, ".json") + ".md",
		}
		return nil
	})
	if os.IsNotExist(err) {
		return pages, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan wiki export: %w", err)
	}
	return pages, nil
}

func wikiContent(content string, meta trac.WikiPage) string {
	footer := wikiFooter(meta)
	if footer == "" {
		return content
	}
	return strings.TrimRight(content, "\n") + "\n\n---\n" + footer
}

func wikiFooter(meta trac.WikiPage) string {
	var footer []string
	if meta.Author != "" {
		footer = append(footer, "Originally by "+meta.Author)
	}
	if !meta.LastModified.IsZero() {
		footer = append(footer, "on "+meta.LastModified.Format("2006-01-02"))
	}
	if len(footer) == 0 {
		return ""
	}
	return "_" + strings.Join(footer, " ") + fmt.Sprintf("%s%d)_\n", wikiFooterMark, meta.Version)
}

type wikiAttachmentRecord struct {
	Page     string `json:"page"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	Target   string `json:"target,omitempty"`
}

type wikiAttachmentMapping struct {
	Attachments []wikiAttachmentRecord `json:"attachments"`
	others      []wikiAttachmentRecord // see noteMapping.others
	target      string
}

func (m *wikiAttachmentMapping) forTarget(target string) {
	m.target = target
	m.Attachments, m.others = SplitByTarget(m.Attachments, target, func(r wikiAttachmentRecord) string { return r.Target })
}

func uploadWikiAttachments(client *gitlab.Client, projectID any, cfg *config.Config, page string, attachments []trac.Attachment, mapping *wikiAttachmentMapping, index map[string]wikiAttachmentRecord, mappingPath string) error {
	for _, attachment := range attachments {
		key := wikiAttachmentKey(page, attachment.Filename)
		if _, ok := index[key]; ok {
			continue
		}

		filename := filepath.Base(attachment.Filename)
		path := filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "attachments", page, filename)
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open wiki attachment %q for %q: %w", attachment.Filename, page, err)
		}
		uploaded, err := client.UploadWikiAttachment(projectID, file, filename, nil)
		closeErr := file.Close()
		if err != nil {
			return fmt.Errorf("upload wiki attachment %q for %q: %w", attachment.Filename, page, err)
		}
		if closeErr != nil {
			return fmt.Errorf("close wiki attachment %q for %q: %w", attachment.Filename, page, closeErr)
		}

		record := wikiAttachmentRecord{
			Page:     page,
			Filename: attachment.Filename,
			URL:      uploaded.Link.URL,
			Markdown: uploaded.Link.Markdown,
			Target:   mapping.target,
		}
		mapping.Attachments = append(mapping.Attachments, record)
		index[key] = record
		if err := saveWikiAttachmentMapping(mappingPath, mapping); err != nil {
			return err
		}
	}

	return nil
}

// wikiAttachmentKey is the key of a page's attachment. Trac's XML-RPC returns
// the file name with the page in front (Page/file.png), the page text has only
// the file name, so both forms give the same key.
func wikiAttachmentKey(page, filename string) string {
	return page + "|" + strings.TrimPrefix(filename, page+"/")
}

// resolveWikiAttachmentRefs points [[Image(file)]] and attachment:file in a
// page at the page's uploaded attachments, like an issue description. What it
// cannot resolve is kept and returned.
func resolveWikiAttachmentRefs(text, page string, index map[string]wikiAttachmentRecord) (string, []string) {
	return resolveAttachmentRefs(text, func(name string) (string, bool) {
		record, ok := index[wikiAttachmentKey(page, ownFile(name, "wiki", page))]
		return record.URL, ok && record.URL != ""
	})
}

// wikiAttachmentSection lists the page's uploaded attachments that text does
// not show or link already.
func wikiAttachmentSection(page string, attachments []trac.Attachment, index map[string]wikiAttachmentRecord, text string) string {
	var lines []string
	for _, attachment := range attachments {
		record, ok := index[wikiAttachmentKey(page, attachment.Filename)]
		if !ok || (record.URL != "" && strings.Contains(text, record.URL)) {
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
	return "\n\n## Attachments\n\n" + strings.Join(lines, "\n")
}

func loadWikiAttachmentMapping(path string) (*wikiAttachmentMapping, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &wikiAttachmentMapping{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read wiki attachment mapping %q: %w", path, err)
	}
	var mapping wikiAttachmentMapping
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("parse wiki attachment mapping %q: %w", path, err)
	}
	return &mapping, nil
}

func saveWikiAttachmentMapping(path string, mapping *wikiAttachmentMapping) error {
	data, err := json.MarshalIndent(wikiAttachmentMapping{Attachments: slices.Concat(mapping.others, mapping.Attachments)}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode wiki attachment mapping: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create wiki attachment mapping directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write wiki attachment mapping: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace wiki attachment mapping: %w", err)
	}
	return nil
}
