package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// InTrac tells which exported objects are gone from Trac. An export leaves the
// files of older exports in data/, so read data/ only with ReadTickets,
// WikiPages and readMilestones, which apply it. Nothing counts as gone without
// the list of a complete export, or when Trac returned an empty list: that is
// more often a missing permission than an empty Trac.
type InTrac struct {
	tickets    map[int64]bool // nil when not known, like the others
	milestones map[string]bool
	wiki       map[string]int64  // latest version
	excluded   map[string]string // excluded page to its latest author
	// Trac returned an empty list of these.
	noTickets, noMilestones, noWiki bool
}

// LoadInTrac reads what the last export recorded.
func LoadInTrac(cfg *config.Config) *InTrac {
	index := state.LoadExportIndex(cfg.ProjectDir, cfg.ExportOptions.ExportDir)
	in := &InTrac{excluded: map[string]string{}}
	for _, page := range state.ExportWikiExcluded(cfg.ProjectDir) {
		in.excluded[page.Name] = page.Author
	}
	in.noTickets = index.Tickets != nil && len(index.Tickets) == 0
	in.noMilestones = index.Milestones != nil && len(index.Milestones) == 0
	in.noWiki = index.Wiki != nil && len(index.Wiki)+len(in.excluded) == 0
	if len(index.Tickets) > 0 {
		in.tickets = make(map[int64]bool, len(index.Tickets))
		for _, id := range index.Tickets {
			in.tickets[int64(id)] = true
		}
	}
	if len(index.Milestones) > 0 {
		in.milestones = make(map[string]bool, len(index.Milestones))
		for _, name := range index.Milestones {
			in.milestones[name] = true
		}
	}
	if !in.noWiki {
		in.wiki = index.Wiki
	}
	return in
}

// TicketGone reports whether the ticket is gone from Trac.
func (in *InTrac) TicketGone(id int64) bool { return in.tickets != nil && !in.tickets[id] }

// PageGone reports whether the wiki page is gone from Trac. An excluded page is
// not.
func (in *InTrac) PageGone(name string) bool {
	if in.wiki == nil {
		return false
	}
	_, found := in.wiki[name]
	_, excluded := in.excluded[name]
	return !found && !excluded
}

func (in *InTrac) milestoneGone(name string) bool {
	return in.milestones != nil && !in.milestones[name]
}

// currentVersion is false for a version of a wiki page that Trac no longer has:
// the page was deleted and created again, or its latest version was deleted.
func (in *InTrac) currentVersion(meta trac.WikiPage) bool {
	latest, found := in.wiki[meta.Name]
	return !found || latest <= 0 || meta.Version <= latest
}

// ReadTickets returns the exported tickets that are still in Trac.
func ReadTickets(cfg *config.Config) ([][]byte, error) {
	in := LoadInTrac(cfg)
	return readTicketFiles(cfg, func(name string) bool {
		id, ok := ticketFileID(name)
		return !ok || !in.TicketGone(id)
	})
}

func readTicketFiles(cfg *config.Config, keep func(name string) bool) ([][]byte, error) {
	return utils.ReadMatchingFiles(ticketsDir(cfg), ".json", os.Stderr, keep)
}

func ticketsDir(cfg *config.Config) string {
	return filepath.Join(cfg.ExportOptions.ExportDir, "tickets")
}

// ticketFileID reads the ID from the name of an exported file, ticket-<id>.json.
func ticketFileID(name string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(name, "ticket-"), ".json"), 10, 64)
	return id, err == nil && name == fmt.Sprintf("ticket-%d.json", id)
}

// ticketFileIDs lists all exported tickets, those that are gone too.
func ticketFileIDs(cfg *config.Config) ([]int64, error) {
	entries, err := os.ReadDir(ticketsDir(cfg))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list exported tickets: %w", err)
	}
	var ids []int64
	for _, entry := range entries {
		if id, ok := ticketFileID(entry.Name()); ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// WikiPages returns the latest exported version of the wiki pages that are
// still in Trac, excluded pages too: see WikiPageFile.LatestAuthor.
func WikiPages(cfg *config.Config) (map[string]WikiPageFile, error) {
	in := LoadInTrac(cfg)
	pages, err := collectWikiPages(wikiDir(cfg), func(meta trac.WikiPage) bool {
		return !in.PageGone(meta.Name) && in.currentVersion(meta)
	})
	if err != nil {
		return nil, err
	}
	for name, author := range in.excluded {
		if page, ok := pages[name]; ok {
			page.tracAuthor = &author
			pages[name] = page
		}
	}
	return pages, nil
}

// allWikiPages returns every exported page, also those gone from Trac. Only for
// finding out where a page in GitLab came from.
func allWikiPages(cfg *config.Config) (map[string]WikiPageFile, error) {
	return collectWikiPages(wikiDir(cfg), func(trac.WikiPage) bool { return true })
}

func wikiDir(cfg *config.Config) string {
	return filepath.Join(cfg.ExportOptions.ExportDir, "wiki")
}

// LatestAuthor is the author of the latest version in Trac, which
// wiki_exclude_authors matches. An export does not write a page it excludes, so
// the files can be an older version by somebody else.
func (p WikiPageFile) LatestAuthor() string {
	if p.tracAuthor != nil {
		return *p.tracAuthor
	}
	return p.Meta.Author
}

// GoneText says what is in data/ but gone from Trac, and so not migrated, or ""
// for nothing. doubt says for which kinds Trac returned an empty list although
// data/ has some; those are migrated.
func GoneText(cfg *config.Config) (gone, doubt string, err error) {
	in := LoadInTrac(cfg)
	var skipped, empties, folders []string
	add := func(kind, folder string, names []string, isGone func(string) bool, empty bool) {
		if empty && len(names) > 0 {
			empties = append(empties, fmt.Sprintf("%ss (%d)", kind, len(names)))
			folders = append(folders, "data/"+folder)
		}
		if names = slices.DeleteFunc(names, func(name string) bool { return !isGone(name) }); len(names) > 0 {
			slices.Sort(names)
			if kind == "ticket" { // by number, as listed
				slices.SortStableFunc(names, func(a, b string) int { return len(a) - len(b) })
			}
			skipped = append(skipped, fmt.Sprintf("%ss (%d): %s", kind, len(names), utils.FirstTen(names)))
		}
	}

	ids, err := ticketFileIDs(cfg)
	if err != nil {
		return "", "", err
	}
	tickets := make([]string, len(ids))
	for i, id := range ids {
		tickets[i] = fmt.Sprintf("#%d", id)
	}
	add("ticket", "tickets", tickets, func(name string) bool {
		id, _ := strconv.ParseInt(name[1:], 10, 64)
		return in.TicketGone(id)
	}, in.noTickets)

	files, err := readMilestoneFiles(cfg)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	milestones := make([]string, len(files))
	for i, m := range files {
		milestones[i] = m.Name
	}
	add("milestone", "milestones", milestones, in.milestoneGone, in.noMilestones)

	all, err := allWikiPages(cfg)
	if err != nil {
		return "", "", err
	}
	pages := make([]string, 0, len(all))
	for name := range all {
		pages = append(pages, name)
	}
	add("wiki page", "wiki", pages, in.PageGone, in.noWiki)

	if len(skipped) > 0 {
		gone = "Not migrated, because the last export did not find them in Trac: " + strings.Join(skipped, "; ") + ". Their files stay in data/. GitLab content from an earlier import stays as it is"
	}
	if len(empties) > 0 {
		doubt = fmt.Sprintf("Trac returned none of these, but data/ has them from an older export: %s. They are still migrated. Check the permissions of the Trac user; if they are really gone, delete %s and export again", strings.Join(empties, ", "), strings.Join(folders, " and "))
	}
	return gone, doubt, nil
}
