package utils

import (
	"regexp"
	"strings"
)

const (
	urlStart = `[a-z][\w+.-]*://`
	// quotedTarget is a target in quotes, which can hold spaces.
	quotedTarget = `(?:"[^"\n]+"|'[^'\n]+')`
	// emailAddress is what Trac takes for an email address.
	emailAddress = `[a-z\d.'+_-]+@(?:[a-z\d_-]+\.)+[a-z](?:[a-z\d-]*[a-z\d])?`
)

// realmStart is how the target of any other link that Trac knows starts.
var realmStart = `\b(?:mailto|wiki|` + strings.Join(tracRealms, "|") + `):`

var (
	// reLinkTarget finds what Trac does not format: a macro; the target, before a
	// label, of [[target|label]] and [target label]; a bare link; and an email
	// address. As in Trac, a bare link ends at a space, <, > or ||, and its last
	// character is a letter, a digit, / or =, so markup and punctuation after it
	// are not part of it. Unlike in Trac it also ends at [[, for a [[BR]] right
	// after it.
	reLinkTarget = regexp.MustCompile(`(?i)(\[\[[\w/+.-]+\??\(.*?\)\]\])` +
		`|(\[\[[^\]|\n]+)(\|[^\]\n]*)?\]\]` +
		`|(\[(?:` + urlStart + `|` + realmStart + `)(?:` + quotedTarget + `[^\s\]]*|[^\s\]]*))([^\]\n]*)\]` +
		`|` + realmStart + quotedTarget +
		`|(?:` + urlStart + `|` + realmStart + `[\p{L}\p{N}/?!#@])(?:(?:[|\[]?[^|\[<>\s])*[|\[]?[\p{L}\p{N}/=])?` +
		`|(` + emailAddress + `)`)
	// reAddressMarkup is the markup right before an email address. An address can
	// contain these characters, but Trac looks for markup first.
	reAddressMarkup = regexp.MustCompile(`^(?:'''|''|__)+`)
	// reTargetMarkup is what a later rule could take for markup. One colon stays
	// visible, because the link rules look for it.
	reTargetMarkup = regexp.MustCompile(`'{2,}|[_^,=]+|::+`)
)

// keepLinkTargets takes the characters that look like markup out of URLs,
// email addresses and other link targets, so no rule formats them. The rest
// stays visible for the link rules. Labels are formatted as usual, except for
// links in them.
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
		case parts[6] != "":
			markup := reAddressMarkup.FindString(m)
			if m[len(markup)] == '@' {
				return m // nothing is left before the @, so it is no address
			}
			return markup + keep(m[len(markup):])
		}
		return keep(m)
	})
}
