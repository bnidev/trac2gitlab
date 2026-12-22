package references

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

// NoWikiPage is why a link to a wiki page stays as it is.
const NoWikiPage = "no imported wiki page with that name"

var (
	// [label](Area:Page.md) is what the export makes of [[Area:Page|label]].
	// Older exports did the same with URLs and Trac objects.
	schemeMdLinkRe = regexp.MustCompile(`\[([^\[\]\n]+)\]\(([A-Za-z][\w.+-]*:[^()<>\n]+)\.md\)`)
	// Older exports broke [[http://url|my label]] into [[label](http://url|my)].
	urlOldDoubleRe = regexp.MustCompile(`\[\[([^\[\]\n]*)\]\((https?://[^()\s]+)\)\]`)
	// A target such as trac:ticket:1.
	prefixedTargetRe = regexp.MustCompile(`^` + Prefixed)
	keptLinkRe       = regexp.MustCompile("\x00K(\\d+)\x00")
)

// KeptLink is a link that becomes text, because nothing in GitLab fits it.
type KeptLink struct {
	Target string // source:trunk/x
	Reason string
	text   string // [source:trunk/x label]
}

// Start is how the text of the link starts, without its label.
func (l KeptLink) Start() string { return strings.TrimSuffix(utils.TracLink(l.Target, ""), "]") }

// KeptLinks returns the links in exported text that Rewrite changes to text and
// that no other rule reports.
func (r *Refs) KeptLinks(text string) []KeptLink {
	if r == nil || !r.enabled {
		return nil
	}
	var links []KeptLink
	utils.OutsideEscapes(text, func(s string) string {
		_, kept := r.repairLinks(s)
		links = append(links, kept...)
		return s
	})
	return links
}

// withoutBrokenLinks repairs the links in text and then applies rewrite, which
// does not see the links that became text.
func (r *Refs) withoutBrokenLinks(text string, rewrite func(string) string) string {
	text, kept := r.repairLinks(text)
	return keptLinkRe.ReplaceAllStringFunc(rewrite(text), func(m string) string {
		i, _ := strconv.Atoi(keptLinkRe.FindStringSubmatch(m)[1])
		return kept[i].text
	})
}

// repairLinks finds the links whose target got .md although it is no wiki page.
// A Trac object goes back to its form in single brackets, for the other rules. A
// target that none of them knows becomes a marker for the returned link.
//
// A URL can really end in .md. So .md is only removed where the label repeats
// the URL without it, and after a slash; the other URLs need a new export.
func (r *Refs) repairLinks(text string) (string, []KeptLink) {
	var kept []KeptLink
	text = urlOldDoubleRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := urlOldDoubleRe.FindStringSubmatch(m)
		target, label, ok := oldDoubleLink(sub[1], sub[2])
		if !ok || strings.ContainsAny(target, " \t") {
			return m
		}
		return "[" + label + "](" + target + ")"
	})
	text = schemeMdLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := schemeMdLinkRe.FindStringSubmatch(m)
		label, target := sub[1], sub[2]
		if utils.IsURL(target) {
			if label == target || strings.HasSuffix(target, "/") {
				return "[" + label + "](" + target + ")"
			}
			return m
		}
		link := utils.TracLink(target, label)
		if utils.ImportResolves(target) {
			return link
		}
		if _, ok := r.wikiTargetURL(target); ok {
			return m
		}
		reason := NoWikiPage
		switch {
		case utils.IsTracRealm(target):
			reason = utils.NoLinkForm
		case prefixedTargetRe.MatchString(target):
			reason = NoPrefix
		}
		kept = append(kept, KeptLink{Target: target, Reason: reason, text: link})
		return fmt.Sprintf("\x00K%d\x00", len(kept)-1)
	})
	return text, kept
}
