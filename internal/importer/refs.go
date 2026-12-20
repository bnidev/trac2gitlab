package importer

import (
	"log/slog"
	"path/filepath"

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

func loadReferences(cfg *config.Config) (*references.Refs, error) {
	pages, err := CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		return nil, err
	}
	return references.Load(references.Options{
		Enabled:        cfg.References.Enabled,
		TicketsFile:    cfg.References.TicketsFile,
		ChangesetsFile: cfg.References.ChangesetsFile,
		WikiFile:       cfg.References.WikiFile,
		WikiPages:      wikiPageNames(cfg, pages),
		BaseURL:        cfg.GitLab.BaseURL,
		ProjectPath:    cfg.GitLab.ProjectPath,
	})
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
