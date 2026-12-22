// Package references rewrites Trac ticket and changeset references for GitLab.
package references

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

type Options struct {
	Enabled bool
	// Tickets are the exported ticket IDs. The importer keeps the ID as the
	// issue number, so each maps to itself unless TicketsFile says otherwise.
	Tickets        []int64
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
	linkedCommits  map[string]struct{}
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
		linkedCommits:  make(map[string]struct{}),
	}
	if !opts.Enabled {
		return r, nil
	}
	for _, id := range opts.Tickets {
		r.tickets[id] = id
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
		if git = strings.TrimSpace(git); git != "" {
			out[strings.ToLower(hg)] = git
		}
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
	return utils.EscapeLinks(utils.OutsideEscapes(text, func(s string) string {
		return r.withoutBrokenLinks(s, func(s string) string {
			return r.rewriteText(r.rewriteTickets(s, true))
		})
	}))
}

// RewriteTitle is Rewrite for an issue title, which cannot hold links: only
// ticket:N on its own becomes #N. Other references stay as Trac text.
func (r *Refs) RewriteTitle(text string) string {
	if r == nil || !r.enabled || text == "" {
		return text
	}
	return utils.OutsideEscapes(text, func(s string) string {
		return r.rewriteTickets(s, false)
	})
}

// RewriteTickets rewrites only the ticket and comment references of text, and
// the broken links of an older export.
func (r *Refs) RewriteTickets(text string) string {
	if r == nil || !r.enabled || text == "" {
		return text
	}
	return utils.EscapeLinks(utils.OutsideEscapes(text, func(s string) string {
		return r.withoutBrokenLinks(s, func(s string) string { return r.rewriteTickets(s, true) })
	}))
}

// TicketSuffix matches the query or anchor after a ticket number, such as
// #comment:2 or ?replyto=1, without the punctuation of the sentence around it.
const TicketSuffix = `[#?]\pL(?:[\pL\pN_:/?&=%+.#@-]*[\pL\pN_/=])?`

// TicketList matches what makes ticket:1-3, #1-3 or #1,2 name several tickets.
// They stay as text: a range can be long, and tickets in it can be missing.
const TicketList = `(?:[-,]\d+)+`

// Prefixed matches a reference with a prefix, such as trac:ticket:1 or
// genshi:wiki:Page. In Trac it is a link to another Trac (InterTrac), or plain
// text if the prefix is unknown, but never a link to this one.
const Prefixed = `(?i:\b[a-z][\w.+-]*:(?:` +
	`(?:comment:\w+:)?ticket:#?\d+(?:` + TicketList + `)?(?:` + TicketSuffix + `|(?:\w|:\S)[^\s\])|]*)?` +
	`|(?:changeset|wiki):(?:"[^"\n]+"|'[^'\n]+'|[^\s\])|<>]*[\pL\pN/=])))`

// NoPrefix is why a Prefixed reference stays as it is.
const NoPrefix = "it has a prefix, like a link to another Trac (InterTrac)"

const quoted = `(?:"[^"\n]+"|'[^'\n]+')`

var (
	// Link targets, URLs, macros the export kept and escaped tickets are never
	// rewritten.
	ticketSkipRe = regexp.MustCompile(`(?i)\]\([^)\n]*\)|https?://[^\s<>"]+|\[\[[^\]\n]*\]\]|!(?:comment:\w+:)?ticket:#?\d+(?:` + TicketSuffix + `)?`)
	// A Markdown link. Its label cannot hold another link.
	ticketLabelRe = regexp.MustCompile(`\[([^\[\]\n]+)(\]\([^)\n]*\))`)
	// The second form, [#1#comment:2 label], is what older versions made of the
	// first one.
	ticketBracketRe = regexp.MustCompile(`(?i)\[(?:(?:comment:(\d+):)?ticket:#?(\d+)([#?][^\s\[\]]*)?|#(\d+)([#?]\pL[^\s\[\]]*))(?:[ \t]+([^\]\n]+))?\]`)
	// The last group is text that makes it another kind of reference, such as
	// ticket:3:file.png, ticket:1-3 or ticket:1,2.
	ticketPlainRe    = regexp.MustCompile(`(?i)(\A|[^\w:/!])(?:comment:(\d+):)?ticket:#?(\d+)(?:(` + TicketSuffix + `)|(` + TicketList + `|\w|:\S))?`)
	ticketRawRe      = regexp.MustCompile(`(\A|[^A-Za-z0-9_/&#])#(\d+)(?:(` + TicketSuffix + `)|(` + TicketList + `)|\b)`)
	commentSuffixRe  = regexp.MustCompile(`(?i)^#comment:(\d+)$`)
	ticketKeptRe     = regexp.MustCompile("\x00T(\\d+)\x00")
	changesetBracket = regexp.MustCompile(`(?i)\[changeset:([0-9a-f]{6,40})(?:[ \t]+([^\]\n]+))?\]`)
	changesetRe      = regexp.MustCompile(`(?i)\bchangeset:([0-9a-f]{6,40})\b`)
	// [changeset:"<rev>/<repository>" label] or changeset:"<rev>". Link targets,
	// macros and an escaped link match without a group.
	changesetQuoted = regexp.MustCompile(`(?i)\]\([^)\n]*\)|\[\[[^\]\n]*\]\]|!changeset:` + quoted +
		`|\[changeset:(` + quoted + `)(?:[ \t]+([^\]\n]+))?\]|\bchangeset:(` + quoted + `)`)
	bracketHashRe   = regexp.MustCompile(`\[([0-9a-f]{6,40})\]`)
	changesetMarker = regexp.MustCompile("\x00C(\\d+)\x00")
	wikiLabelRe     = regexp.MustCompile(`(?i)\[wiki:([^\s\]]+)\s+([^\]]+)\]`)
	wikiBracketRe   = regexp.MustCompile(`(?i)\[wiki:([^\]]+)\]`)
	// Link targets, URLs, macros and attachment:file:wiki:Page, a file of that
	// page, match without a group and stay as they are.
	wikiPrefixRe = regexp.MustCompile(`(?i)\]\([^)\n]*\)|https?://[^\s<>"]+|\[\[[^\]\n]*\]\]|!wiki:\S+|\battachment:(?:"[^"\n]*"?:|[^\s"]*?:)?wiki:[^\s\]]+|\bwiki:([^\s\]|<>]+)`)
	wikiMdLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\.md\)`)
	// Older exports broke [[wiki:Page|My label]] into [[label](Page|My.md)].
	wikiOldDoubleRe = regexp.MustCompile(`\[\[([^\[\]\n]*)\]\(([^)\n]+)\.md\)\]`)
	// The links the export writes for a wiki page, [Label](Page.md) and
	// [Label](<Page Name.md#section>). The target is the first or second group.
	wikiExportedRe = regexp.MustCompile(`\[[^\[\]\n]*\]\((?:<([^<>\n]+?)\.md(?:#[^<>\n]*)?>|([^)<>\n]+)\.md)\)`)
	schemeRe       = regexp.MustCompile(`^[\w.+-]+:`)
	// Link targets and wiki:Area:wiki:Page, a page of this Trac, match without a
	// group.
	prefixedRe     = regexp.MustCompile(`\]\([^)\n]*\)|(?i:\bwiki:\S+)|(` + Prefixed + `)`)
	prefixedKeptRe = regexp.MustCompile("\x00P(\\d+)\x00")
	// The export writes a quoted page name as [Label](<Page Name.md#section>).
	wikiAngleLinkRe = regexp.MustCompile(`\]\(<([^<>\n]+?)\.md(?:#([^<>\n]*))?>\)`)
	// [wiki:"Page Name" Label] or wiki:"Page Name".
	wikiQuotedRe = regexp.MustCompile(`(?i)\[wiki:("[^"\n]+"|'[^'\n]+')(?:\s+([^\]]+))?\]|\bwiki:("[^"\n]+"|'[^'\n]+')`)
)

// rewriteTickets rewrites ticket:N as #N, and comment:M:ticket:N and
// ticket:N#comment:M as a link to the issue. The note itself is not known here:
// descriptions are imported before any comment. Any other suffix, such as
// ticket:N#anchor, also gives a link to the issue and shows in its text.
// Tickets without a mapping stay as text. links allows Markdown links; without
// it only references that become #N are rewritten.
func (r *Refs) rewriteTickets(text string, links bool) string {
	// Finished text is kept aside, so no later pattern can change it again.
	var kept []string
	keep := func(s string) string {
		kept = append(kept, s)
		return fmt.Sprintf("\x00T%d\x00", len(kept)-1)
	}
	rewrite := func(m, comment, ticket, suffix, label string) string {
		if sub := commentSuffixRe.FindStringSubmatch(suffix); sub != nil && comment == "" {
			comment, suffix = sub[1], ""
		}
		iid, ok := r.ticketIID(ticket)
		if !ok || (!links && (comment != "" || suffix != "" || label != "")) {
			return keep(m)
		}
		ref := fmt.Sprintf("#%d%s", iid, suffix)
		if comment == "" && suffix == "" && label == "" {
			return keep(ref)
		}
		if comment != "" {
			ref = fmt.Sprintf("comment %s of %s", comment, ref)
		}
		if r.baseURL == "" || r.projectPath == "" {
			if label != "" {
				ref = fmt.Sprintf("%s (%s)", label, ref)
			}
			return keep(ref)
		}
		if label != "" {
			ref = label
		}
		return keep(fmt.Sprintf("[%s](%s/%s/-/issues/%d)", ref, r.baseURL, r.projectPath, iid))
	}

	text = ticketLabelRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := ticketLabelRe.FindStringSubmatch(m)
		plain := *r
		plain.baseURL = "" // no links
		return keep("[" + plain.rewriteTickets(sub[1], links) + sub[2])
	})
	text = ticketSkipRe.ReplaceAllStringFunc(text, keep)
	text = ticketBracketRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := ticketBracketRe.FindStringSubmatch(m)
		return rewrite(m, sub[1], sub[2]+sub[4], sub[3]+sub[5], strings.TrimSpace(sub[6]))
	})
	text = ticketPlainRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := ticketPlainRe.FindStringSubmatch(m)
		if sub[5] != "" {
			return m
		}
		return sub[1] + rewrite(strings.TrimPrefix(m, sub[1]), sub[2], sub[3], sub[4], "")
	})
	text = ticketRawRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := ticketRawRe.FindStringSubmatch(m)
		if sub[4] != "" {
			// GitLab links the #1 of #1-3 to issue 1, which can be another
			// ticket. A backslash prevents that, but would show in a title.
			if iid, ok := r.ticketIID(sub[2]); links && ok && strconv.FormatInt(iid, 10) != sub[2] {
				return strings.TrimSuffix(sub[1], `\`) + keep(`\#`+sub[2]+sub[4])
			}
			return m
		}
		return sub[1] + rewrite(strings.TrimPrefix(m, sub[1]), "", sub[2], sub[3], "")
	})

	// Kept text can hold other kept text, such as a reference inside a macro.
	var restore func(string) string
	restore = func(s string) string {
		return ticketKeptRe.ReplaceAllStringFunc(s, func(m string) string {
			i, _ := strconv.Atoi(ticketKeptRe.FindStringSubmatch(m)[1])
			return restore(kept[i])
		})
	}
	return restore(text)
}

// rewriteText rewrites changeset and wiki references. rewriteTickets leaves out
// those with a prefix on its own.
func (r *Refs) rewriteText(text string) string {
	var prefixed []string
	text = prefixedRe.ReplaceAllStringFunc(text, func(m string) string {
		if prefixedRe.FindStringSubmatch(m)[1] == "" {
			return m
		}
		prefixed = append(prefixed, m)
		return fmt.Sprintf("\x00P%d\x00", len(prefixed)-1)
	})
	return prefixedKeptRe.ReplaceAllStringFunc(r.rewriteLocal(text), func(m string) string {
		i, _ := strconv.Atoi(prefixedKeptRe.FindStringSubmatch(m)[1])
		return prefixed[i]
	})
}

func (r *Refs) rewriteLocal(text string) string {
	// Protect generated links so later patterns cannot rewrite them again.
	var links []string
	protect := func(link string) string {
		links = append(links, link)
		return fmt.Sprintf("\x00C%d\x00", len(links)-1)
	}
	text = changesetQuoted.ReplaceAllStringFunc(text, func(m string) string {
		sub := changesetQuoted.FindStringSubmatch(m)
		target := sub[1] + sub[3]
		if target == "" {
			return m
		}
		ref := quotedRevision(target)
		if link, ok := r.changesetLink(ref, strings.TrimSpace(sub[2])); ok {
			return protect(link)
		}
		r.noteUnresolved(ref)
		return m
	})
	text = changesetBracket.ReplaceAllStringFunc(text, func(m string) string {
		sub := changesetBracket.FindStringSubmatch(m)
		ref := sub[1]
		if link, ok := r.changesetLink(ref, strings.TrimSpace(sub[2])); ok {
			return protect(link)
		}
		r.noteUnresolved(ref)
		return m
	})
	text = changesetRe.ReplaceAllStringFunc(text, func(m string) string {
		ref := changesetRe.FindStringSubmatch(m)[1]
		if link, ok := r.changesetLink(ref, ""); ok {
			return protect(link)
		}
		r.noteUnresolved(ref)
		return m
	})
	text = bracketHashRe.ReplaceAllStringFunc(text, func(m string) string {
		ref := bracketHashRe.FindStringSubmatch(m)[1]
		if link, ok := r.changesetLink(ref, ""); ok {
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
		if link, ok := r.wikiTargetURL(target); ok {
			return fmt.Sprintf("[%s](%s)", label, link)
		}
		return m
	})
	text = wikiOldDoubleRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiOldDoubleRe.FindStringSubmatch(m)
		target, label, ok := oldDoubleLink(sub[1], sub[2])
		if !ok {
			return m
		}
		if link, ok := r.wikiTargetURL(target); ok {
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
		if url, ok := r.wikiTargetURL(sub[1]); ok {
			return fmt.Sprintf("[%s](%s)", sub[2], url)
		}
		return m
	})
	text = wikiBracketRe.ReplaceAllStringFunc(text, func(m string) string {
		page := wikiBracketRe.FindStringSubmatch(m)[1]
		if url, ok := r.wikiTargetURL(page); ok {
			return fmt.Sprintf("[%s](%s)", page, url)
		}
		return m
	})
	text = wikiPrefixRe.ReplaceAllStringFunc(text, func(m string) string {
		target := wikiPrefixRe.FindStringSubmatch(m)[1]
		if target == "" {
			return m
		}
		if url, ok := r.wikiURL(target); ok {
			return fmt.Sprintf("[%s](%s)", target, url)
		}
		// Like in Trac, punctuation after the link is not part of it.
		link := strings.TrimRightFunc(target, func(c rune) bool {
			return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("_/=", c)
		})
		if url, ok := r.wikiTargetURL(link); ok {
			return fmt.Sprintf("[%s](%s)%s", link, url, target[len(link):])
		}
		return m
	})
	text = wikiMdLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := wikiMdLinkRe.FindStringSubmatch(m)
		if url, ok := r.wikiTargetURL(sub[2]); ok {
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

// wikiTargetURL is wikiSectionURL for a Trac target, Page or Page#section.
func (r *Refs) wikiTargetURL(target string) (string, bool) {
	if link, ok := r.wikiURL(target); ok {
		return link, true
	}
	page, section, _ := strings.Cut(target, "#")
	return r.wikiSectionURL(page, section)
}

// oldDoubleLink puts together the target and label of [[wiki:Target|Label]]
// from the parts an older export cut at the first space.
func oldDoubleLink(label, target string) (string, string, bool) {
	whole := target
	if label != target {
		whole += " " + label
	}
	whole = strings.ReplaceAll(whole, `\|`, "|") // escaped in a table
	target, label, ok := strings.Cut(whole, "|")
	target = strings.TrimSpace(target)
	if len(target) > 2 && (target[0] == '"' || target[0] == '\'') && target[len(target)-1] == target[0] {
		target = target[1 : len(target)-1]
	}
	if label = strings.TrimSpace(label); label == "" {
		label = target
	}
	return target, label, ok
}

// WikiLinks returns the Markdown links in text that the export made for wiki
// pages, leaving out those to URLs and other Trac objects such as ticket:3.
// After Rewrite, these are the links it could not resolve.
func WikiLinks(text string) []string {
	var links []string
	for _, m := range wikiExportedRe.FindAllStringSubmatch(text, -1) {
		if !strings.Contains(m[1], "://") && !schemeRe.MatchString(m[2]) {
			links = append(links, m[0])
		}
	}
	return links
}

func normalizePage(page string) string {
	return strings.ToLower(strings.TrimSpace(page))
}

// Slug is the slug GitLab gives a wiki page with this title: runs of spaces
// become one dash, those around a slash go away, and everything else stays,
// umlauts and upper case included.
func Slug(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = strings.Join(strings.Fields(part), "-")
	}
	return strings.Join(parts, "/")
}

// escapeSlug makes a slug safe inside a link, keeping the folder slashes.
func escapeSlug(slug string) string {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func (r *Refs) ticketIID(id string) (int64, bool) {
	tid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, false
	}
	iid, ok := r.tickets[tid]
	return iid, ok
}

// ListChanged reports whether the mapping changes the number of a ticket that
// list, such as #1-3 or #1,3, names. The list stays as it is in Trac.
func (r *Refs) ListChanged(list string) bool {
	for _, part := range strings.Split(strings.TrimPrefix(list, "#"), ",") {
		ends := strings.Split(part, "-")
		first, err := strconv.ParseInt(ends[0], 10, 64)
		if err != nil {
			continue
		}
		last := first
		if len(ends) > 1 {
			if last, err = strconv.ParseInt(ends[1], 10, 64); err != nil {
				continue
			}
		}
		for id, iid := range r.tickets {
			if id != iid && first <= id && id <= last {
				return true
			}
		}
	}
	return false
}

// changesetLink returns a link to the commit of a changeset. The label is the
// short hash if there is none.
func (r *Refs) changesetLink(ref, label string) (string, bool) {
	sha, ok := r.resolveChangeset(ref)
	if !ok {
		return "", false
	}
	if r.linkedCommits != nil {
		r.linkedCommits[sha] = struct{}{}
	}
	short := ref[:min(len(ref), 8)]
	if r.baseURL == "" || r.projectPath == "" {
		if label != "" {
			return fmt.Sprintf("%s (%s)", label, short), true
		}
		return short, true
	}
	if label == "" {
		label = short
	}
	return fmt.Sprintf("[%s](%s/%s/-/commit/%s)", label, r.baseURL, r.projectPath, sha), true
}

func (r *Refs) resolveChangeset(ref string) (string, bool) {
	ref = strings.ToLower(ref)
	if sha, ok := r.changesets[ref]; ok {
		return sha, true
	}
	if len(ref) < 6 || len(ref) >= 40 { // too short, or a full hash
		return "", false
	}
	for hg, sha := range r.changesets {
		if strings.HasPrefix(hg, ref) {
			return sha, true
		}
	}
	return "", false
}

// quotedRevision returns the revision in "<rev>/<repository>", with its quotes.
func quotedRevision(target string) string {
	rev, _, _ := strings.Cut(target[1:len(target)-1], "/")
	return strings.TrimSpace(rev)
}

// HasCommit reports whether Rewrite links the first changeset that text names
// in brackets, so the mapping has a Git commit for it.
func (r *Refs) HasCommit(text string) bool {
	if r == nil {
		return false
	}
	ref, first := "", len(text)
	for _, re := range []*regexp.Regexp{changesetQuoted, changesetBracket} {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if m[2] < 0 {
				continue
			}
			if m[0] < first {
				ref, first = text[m[2]:m[3]], m[0]
				if re == changesetQuoted {
					ref = quotedRevision(ref)
				}
			}
			break
		}
	}
	_, ok := r.resolveChangeset(ref)
	return ok
}

// LinkedCommits returns the Git commits that the text rewritten so far links
// to, sorted.
func (r *Refs) LinkedCommits() []string {
	return slices.Sorted(maps.Keys(r.linkedCommits))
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
