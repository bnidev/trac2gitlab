package utils

import (
	"regexp"
	"strings"
)

const (
	urlStart = `[a-z][\w+.-]*://`
	// quotedTarget is a target in quotes, which can hold spaces.
	quotedTarget = `(?:"[^"\n]+"|'[^'\n]+')`
)

// realmStart is how the target of any other link that Trac knows starts.
var realmStart = `\b(?:mailto|wiki|` + strings.Join(tracRealms, "|") + `):`

var (
	// reLinkTarget finds what Trac does not format: a macro; the target, before a
	// label, of [[target|label]] and [target label]; and a bare link. As in Trac, a
	// bare link ends at a space, <, > or ||, and its last character is a letter,
	// a digit, / or =, so markup and punctuation after it are not part of it.
	// Unlike in Trac it also ends at [[, for a [[BR]] right after it.
	reLinkTarget = regexp.MustCompile(`(?i)(\[\[[\w/+.-]+\??\(.*?\)\]\])` +
		`|(\[\[[^\]|\n]+)(\|[^\]\n]*)?\]\]` +
		`|(\[(?:` + urlStart + `|` + realmStart + `)(?:` + quotedTarget + `[^\s\]]*|[^\s\]]*))([^\]\n]*)\]` +
		`|` + realmStart + quotedTarget +
		`|(?:` + urlStart + `|` + realmStart + `[\p{L}\p{N}/?!#@])(?:(?:[|\[]?[^|\[<>\s])*[|\[]?[\p{L}\p{N}/=])?`)
	// reTargetMarkup is what a later rule could take for markup. One colon stays
	// visible, because the link rules look for it.
	reTargetMarkup = regexp.MustCompile(`'{2,}|[_^,=]+|::+`)
)

// keepLinkTargets takes the characters that look like markup out of URLs and
// other link targets, so no rule formats them. The rest stays visible for the
// link rules. Labels are formatted as usual, except for links in them.
func keepLinkTargets(text string, code *codeStore) string {
	keep := func(target string) string {
		return reTargetMarkup.ReplaceAllStringFunc(target, func(m string) string {
			if m[0] == ':' {
				return ":" + code.keep(m[1:])
			}
			return code.keep(m)
		})
	}
	return reLinkTarget.ReplaceAllStringFunc(text, func(m string) string {
		parts := reLinkTarget.FindStringSubmatch(m)
		switch {
		case parts[2] != "":
			return keep(parts[2]) + keepLinkTargets(parts[3], code) + "]]"
		case parts[4] != "":
			return keep(parts[4]) + keepLinkTargets(parts[5], code) + "]"
		}
		return keep(m)
	})
}
