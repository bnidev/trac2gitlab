// Package references rewrites Trac ticket and changeset references for GitLab.
package references

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

type Options struct {
	Enabled        bool
	TicketsFile    string
	ChangesetsFile string
	WikiFile       string
	WikiPages      []string
	BaseURL        string
	ProjectPath    string
}

type Refs struct {
	enabled        bool
	tickets        map[int64]int64
	changesets     map[string]string
	wiki           map[string]string
	baseURL        string
	projectPath    string
	unresolvedRefs map[string]struct{}
}

type ticketFile struct {
	Tickets map[string]int64 `json:"tickets"`
}

type changesetFile struct {
	Changesets map[string]string `json:"changesets"`
}

type wikiFile struct {
	Pages map[string]string `json:"pages"`
}

func Load(opts Options) (*Refs, error) {
	r := &Refs{
		enabled:        opts.Enabled,
		tickets:        make(map[int64]int64),
		changesets:     make(map[string]string),
		wiki:           make(map[string]string),
		baseURL:        strings.TrimRight(opts.BaseURL, "/"),
		projectPath:    strings.Trim(opts.ProjectPath, "/"),
		unresolvedRefs: make(map[string]struct{}),
	}
	if !opts.Enabled {
		return r, nil
	}
	if err := loadTickets(opts.TicketsFile, r.tickets); err != nil {
		return nil, fmt.Errorf("load ticket mapping: %w", err)
	}
	if err := loadChangesets(opts.ChangesetsFile, r.changesets); err != nil {
		return nil, fmt.Errorf("load changeset mapping: %w", err)
	}
	if err := loadWiki(opts.WikiFile, r.wiki); err != nil {
		return nil, fmt.Errorf("load wiki mapping: %w", err)
	}
	for _, page := range opts.WikiPages {
		key := normalizePage(page)
		if _, ok := r.wiki[key]; !ok {
			r.wiki[key] = escapeSlug(Slug(page))
		}
	}
	return r, nil
}

func loadTickets(path string, out map[int64]int64) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var file ticketFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for key, iid := range file.Tickets {
		id, err := strconv.ParseInt(key, 10, 64)
		if err == nil {
			out[id] = iid
		}
	}
	return nil
}

func loadChangesets(path string, out map[string]string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var file changesetFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for hg, git := range file.Changesets {
		out[strings.ToLower(hg)] = git
	}
	return nil
}

func loadWiki(path string, out map[string]string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var file wikiFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for page, slug := range file.Pages {
		out[normalizePage(page)] = slug
	}
	return nil
}

func (r *Refs) Rewrite(text string) string {
	if r == nil || !r.enabled || text == "" {
		return text
	}
	return utils.OutsideCode(text, r.rewriteText)
}

var (
	ticketBracketRe  = regexp.MustCompile(`(?i)\[ticket:#?(\d+)\]`)
	ticketPrefixRe   = regexp.MustCompile(`(?i)\bticket:#?(\d+)\b`)
	ticketRawRe      = regexp.MustCompile(`(\A|[^A-Za-z0-9_/&#])#(\d+)\b`)
	ticketMarkerRe   = regexp.MustCompile("\x00T(\\d+)\x00")
	changesetBracket = regexp.MustCompile(`(?i)\[changeset:([0-9a-f]{6,40})\]`)
	changesetRe      = regexp.MustCompile(`(?i)\bchangeset:([0-9a-f]{6,40})\b`)
	bracketHashRe    = regexp.MustCompile(`\[([0-9a-f]{6,40})\]`)
	changesetMarker  = regexp.MustCompile("\x00C(\\d+)\x00")
	wikiLabelRe      = regexp.MustCompile(`(?i)\[wiki:([^\s\]]+)\s+([^\]]+)\]`)
	wikiBracketRe    = regexp.MustCompile(`(?i)\[wiki:([^\]]+)\]`)
	wikiPrefixRe     = regexp.MustCompile(`(?i)\bwiki:([^\s\]]+)`)
	wikiMdLinkRe     = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\.md\)`)
	// The export writes a quoted page name as [Label](<Page Name.md#section>).
	wikiAngleLinkRe = regexp.MustCompile(`\]\(<([^<>\n]+?)\.md(?:#([^<>\n]*))?>\)`)
	// [wiki:"Page Name" Label] or wiki:"Page Name".
	wikiQuotedRe = regexp.MustCompile(`(?i)\[wiki:("[^"\n]+"|'[^'\n]+')(?:\s+([^\]]+))?\]|\bwiki:("[^"\n]+"|'[^'\n]+')`)
)

func (r *Refs) rewriteText(text string) string {
	// Replace explicit ticket forms first, using a marker so the raw # pass
	// cannot rewrite an already-rewritten ID a second time.
	text = ticketBracketRe.ReplaceAllStringFunc(text, func(m string) string {
		id := ticketBracketRe.FindStringSubmatch(m)[1]
		if iid, ok := r.ticketIID(id); ok {
			return marker(iid)
		}
		return m
	})
	text = ticketPrefixRe.ReplaceAllStringFunc(text, func(m string) string {
		id := ticketPrefixRe.FindStringSubmatch(m)[1]
		if iid, ok := r.ticketIID(id); ok {
			return marker(iid)
		}
		return m
	})
	text = ticketRawRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := ticketRawRe.FindStringSubmatch(m)
		if iid, ok := r.ticketIID(sub[2]); ok {
			return sub[1] + marker(iid)
		}
		return m
	})
	text = ticketMarkerRe.ReplaceAllString(text, "#$1")

	// Protect generated links so later patterns cannot rewrite them again.
	var links []string
	protect := func(link string) string {
		links = append(links, link)
		return fmt.Sprintf("\x00C%d\x00", len(links)-1)
	}
	text = changesetBracket.ReplaceAllStringFunc(text, func(m string) string {
		ref := changesetBracket.FindStringSubmatch(m)[1]
		if link, ok := r.changesetLink(ref); ok {
			return protect(link)
		}
		r.noteUnresolved(ref)
		return m
	})
	text = changesetRe.ReplaceAllStringFunc(text, func(m string) string {
		ref := changesetRe.FindStringSubmatch(m)[1]
		if link, ok := r.changesetLink(ref); ok {
			return protect(link)
		}
		r.noteUnresolved(ref)
		return m
	})
	text = bracketHashRe.ReplaceAllStringFunc(text, func(m string) string {
		ref := bracketHashRe.FindStringSubmatch(m)[1]
		if link, ok := r.changesetLink(ref); ok {
			return protect(link)
		}
		return m
	})
	text = changesetMarker.ReplaceAllStringFunc(text, func(m string) string {
		idx, _ := strconv.Atoi(changesetMarker.FindStringSubmatch(m)[1])
		return links[idx]
	})

	text = wikiQuotedRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiQuotedRe.FindStringSubmatch(m)
		quoted, label := sub[1]+sub[3], sub[2]
		target := quoted[1 : len(quoted)-1]
		if label == "" {
			label = target
		}
		page, section, _ := strings.Cut(target, "#")
		if link, ok := r.wikiSectionURL(page, section); ok {
			return fmt.Sprintf("[%s](%s)", label, link)
		}
		return m
	})
	text = wikiAngleLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiAngleLinkRe.FindStringSubmatch(m)
		if link, ok := r.wikiSectionURL(sub[1], sub[2]); ok {
			return "](" + link + ")"
		}
		return m
	})
	text = wikiLabelRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiLabelRe.FindStringSubmatch(m)
		if url, ok := r.wikiURL(sub[1]); ok {
			return fmt.Sprintf("[%s](%s)", sub[2], url)
		}
		return m
	})
	text = wikiBracketRe.ReplaceAllStringFunc(text, func(m string) string {
		page := wikiBracketRe.FindStringSubmatch(m)[1]
		if url, ok := r.wikiURL(page); ok {
			return fmt.Sprintf("[%s](%s)", page, url)
		}
		return m
	})
	text = wikiPrefixRe.ReplaceAllStringFunc(text, func(m string) string {
		page := wikiPrefixRe.FindStringSubmatch(m)[1]
		if url, ok := r.wikiURL(page); ok {
			return fmt.Sprintf("[%s](%s)", page, url)
		}
		return m
	})
	text = wikiMdLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiMdLinkRe.FindStringSubmatch(m)
		if url, ok := r.wikiURL(sub[2]); ok {
			return fmt.Sprintf("[%s](%s)", sub[1], url)
		}
		return m
	})
	return text
}

func (r *Refs) wikiURL(page string) (string, bool) {
	slug, ok := r.wiki[normalizePage(page)]
	if !ok {
		return "", false
	}
	if r.baseURL == "" || r.projectPath == "" {
		return slug, true
	}
	return fmt.Sprintf("%s/%s/-/wikis/%s", r.baseURL, r.projectPath, slug), true
}

// wikiSectionURL is wikiURL for a page and an optional section of it, escaped
// so the result is a valid link target.
func (r *Refs) wikiSectionURL(page, section string) (string, bool) {
	link, ok := r.wikiURL(page)
	if ok && section != "" {
		link += "#" + url.PathEscape(section)
	}
	return link, ok
}

func normalizePage(page string) string {
	return strings.ToLower(strings.TrimSpace(page))
}

// Slug is the slug GitLab gives a wiki page with this title: runs of spaces
// become one dash, everything else stays, umlauts and upper case included.
func Slug(name string) string {
	return strings.Join(strings.Fields(name), "-")
}

// escapeSlug makes a slug safe inside a link, keeping the folder slashes.
func escapeSlug(slug string) string {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func marker(iid int64) string {
	return "\x00T" + strconv.FormatInt(iid, 10) + "\x00"
}

func (r *Refs) ticketIID(id string) (int64, bool) {
	tid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, false
	}
	iid, ok := r.tickets[tid]
	return iid, ok
}

func (r *Refs) changesetLink(ref string) (string, bool) {
	sha, ok := r.resolveChangeset(ref)
	if !ok {
		return "", false
	}
	label := ref
	if len(label) > 8 {
		label = label[:8]
	}
	if r.baseURL == "" || r.projectPath == "" {
		return label, true
	}
	return fmt.Sprintf("[%s](%s/%s/-/commit/%s)", label, r.baseURL, r.projectPath, sha), true
}

func (r *Refs) resolveChangeset(ref string) (string, bool) {
	ref = strings.ToLower(ref)
	if sha, ok := r.changesets[ref]; ok {
		return sha, true
	}
	if len(ref) < 6 {
		return "", false
	}
	for hg, sha := range r.changesets {
		if strings.HasPrefix(hg, ref) {
			return sha, true
		}
	}
	return "", false
}

func (r *Refs) noteUnresolved(ref string) {
	if r.unresolvedRefs == nil {
		return
	}
	r.unresolvedRefs[strings.ToLower(ref)] = struct{}{}
}

// UnresolvedChangesets returns the number of distinct changeset references that
// could not be mapped to a Git commit, either because no mapping file was loaded
// or because the reference is not in it. Used to report references left as-is.
func (r *Refs) UnresolvedChangesets() int {
	if r == nil {
		return 0
	}
	return len(r.unresolvedRefs)
}
