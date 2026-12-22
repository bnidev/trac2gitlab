package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// wikiRecord says which Trac page a GitLab wiki page was imported from. GitLab
// shows "My Page" and "My-Page" the same way, so the page itself cannot tell.
type wikiRecord struct {
	Page   string `json:"page"`
	Slug   string `json:"slug"`
	Target string `json:"target"`
}

type wikiMapping struct {
	Pages []wikiRecord `json:"pages"`
}

func wikiRecordsPath(cfg *config.Config) string {
	return filepath.Join(cfg.ExportOptions.ExportDir, "trac-wiki-pages.json")
}

func loadWikiMapping(cfg *config.Config) (*wikiMapping, error) {
	path := wikiRecordsPath(cfg)
	var mapping wikiMapping
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &mapping, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read wiki page mapping %q: %w", path, err)
	}
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("parse wiki page mapping %q: %w", path, err)
	}
	return &mapping, nil
}

func saveWikiMapping(cfg *config.Config, mapping *wikiMapping) error {
	data, err := json.MarshalIndent(mapping, "", "  ")
	if err != nil {
		return fmt.Errorf("encode wiki page mapping: %w", err)
	}
	path := wikiRecordsPath(cfg)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write wiki page mapping: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace wiki page mapping: %w", err)
	}
	return nil
}

// WikiOwners tells which Trac page a GitLab wiki page was imported from.
type WikiOwners struct {
	target  string
	mapping *wikiMapping
	pages   map[string]WikiPageFile
}

// LoadWikiOwners looks at all exported pages, also excluded ones and those gone
// from Trac: such a page can have been imported before.
func LoadWikiOwners(cfg *config.Config, target string) (*WikiOwners, error) {
	pages, err := allWikiPages(cfg)
	if err != nil {
		return nil, err
	}
	mapping, err := loadWikiMapping(cfg)
	if err != nil {
		return nil, err
	}
	return &WikiOwners{target: target, mapping: mapping, pages: pages}, nil
}

// Owner returns the Trac page current was imported from, or "" when that is not
// certain. sameSlug lists the exported pages that get exactly this slug.
//
// Older versions kept no records. Then the slug, whose upper and lower case
// GitLab keeps, and the footer decide, and only if they leave a single page.
func (o *WikiOwners) Owner(current *gitlab.Wiki) (owner string, sameSlug []string) {
	var possible []string
	for name, page := range o.pages {
		if references.Slug(name) != current.Slug {
			continue
		}
		sameSlug = append(sameSlug, name)
		if mayComeFrom(current.Content, page.Meta) {
			possible = append(possible, name)
		}
	}
	sort.Strings(sameSlug)
	if r := o.record(current.Slug); r != nil {
		return r.Page, sameSlug
	}
	if len(possible) == 1 {
		return possible[0], sameSlug
	}
	return "", sameSlug
}

func (o *WikiOwners) record(slug string) *wikiRecord {
	for i := range o.mapping.Pages {
		if r := &o.mapping.Pages[i]; r.Target == o.target && strings.EqualFold(r.Slug, slug) {
			return r
		}
	}
	return nil
}

// set records that the GitLab page slug now holds the Trac page name.
func (o *WikiOwners) set(cfg *config.Config, slug, name string) error {
	r := o.record(slug)
	switch {
	case r == nil:
		o.mapping.Pages = append(o.mapping.Pages, wikiRecord{Page: name, Slug: slug, Target: o.target})
	case r.Page == name:
		return nil
	default:
		r.Page, r.Slug = name, slug
	}
	return saveWikiMapping(cfg, o.mapping)
}

// mayComeFrom reports whether the footer in content fits a version of the page:
// the exported one, or an older one, whose author and date are not known here.
func mayComeFrom(content string, meta trac.WikiPage) bool {
	if strings.Contains(content, strings.TrimSpace(wikiFooter(meta))) {
		return true
	}
	for v := int64(1); v < meta.Version; v++ {
		if strings.Contains(content, fmt.Sprintf("%s%d)", wikiFooterMark, v)) {
			return true
		}
	}
	return false
}

// importedWikiPages leaves out the pages the configuration excludes.
func importedWikiPages(cfg *config.Config, pages map[string]WikiPageFile) map[string]WikiPageFile {
	imported := make(map[string]WikiPageFile, len(pages))
	for name, page := range pages {
		if !cfg.ExportOptions.WikiExcluded(name, page.LatestAuthor()) {
			imported[name] = page
		}
	}
	return imported
}

// wikiPagesByKey groups the pages by WikiSlugKey. GitLab has only one page per
// key: it refuses a second one, also when only the case differs.
func wikiPagesByKey(pages map[string]WikiPageFile) map[string][]string {
	byKey := make(map[string][]string, len(pages))
	for name := range pages {
		key := WikiSlugKey(name)
		byKey[key] = append(byKey[key], name)
	}
	return byKey
}

// wikiCollisions returns an error that names all pages that would become the
// same GitLab page.
func wikiCollisions(byKey map[string][]string) error {
	var groups []string
	for _, names := range byKey {
		if len(names) < 2 {
			continue
		}
		quoted := make([]string, len(names))
		for i, name := range names {
			quoted[i] = fmt.Sprintf("%q", name)
		}
		sort.Strings(quoted)
		groups = append(groups, strings.Join(quoted, " and "))
	}
	if len(groups) == 0 {
		return nil
	}
	sort.Strings(groups)
	return fmt.Errorf("these Trac wiki pages would become the same GitLab page, because GitLab turns spaces into dashes and ignores upper and lower case: %s; "+
		"rename one of them in Trac and export again, or leave one out with wiki_exclude", strings.Join(groups, ", "))
}
