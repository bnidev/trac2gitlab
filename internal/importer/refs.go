package importer

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/references"
)

// warnUnresolvedChangesets reports changeset references that could not be
// rewritten (no mapping loaded, or no matching entry), so they are not left
// unresolved silently.
func warnUnresolvedChangesets(refs *references.Refs) {
	if n := refs.UnresolvedChangesets(); n > 0 {
		slog.Warn("changeset references left unresolved (no mapping or no match)", "count", n)
	}
}

// LoadReferences loads what the import needs to rewrite Trac references.
func LoadReferences(cfg *config.Config) (*references.Refs, error) {
	pages, err := CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		return nil, err
	}
	tickets, err := exportedTicketIDs(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"))
	if err != nil {
		return nil, err
	}
	return references.Load(references.Options{
		Enabled:        cfg.References.Enabled,
		Tickets:        tickets,
		TicketsFile:    cfg.References.TicketsFile,
		ChangesetsFile: cfg.References.ChangesetsFile,
		WikiFile:       cfg.References.WikiFile,
		WikiPages:      wikiPageNames(cfg, pages),
		BaseURL:        cfg.GitLab.BaseURL,
		ProjectPath:    cfg.GitLab.ProjectPath,
	})
}

// exportedTicketIDs reads the ticket IDs from the names of the exported files,
// ticket-<id>.json.
func exportedTicketIDs(dir string) ([]int64, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list exported tickets: %w", err)
	}
	var ids []int64
	for _, entry := range entries {
		name := strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "ticket-"), ".json")
		if id, err := strconv.ParseInt(name, 10, 64); err == nil && entry.Name() == fmt.Sprintf("ticket-%d.json", id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// wikiPageNames lists the exported pages that will exist in GitLab. Pages
// excluded by wiki_exclude or wiki_exclude_authors can still sit in data/wiki
// (a wizard export keeps everything), but the importer skips them, so a link
// to one must stay as written instead of pointing at a page that is never
// created.
func wikiPageNames(cfg *config.Config, pages map[string]WikiPageFile) []string {
	names := make([]string, 0, len(pages))
	for name, page := range pages {
		if cfg.ExportOptions.WikiExcluded(name, page.Meta.Author) {
			continue
		}
		names = append(names, name)
	}
	return names
}
