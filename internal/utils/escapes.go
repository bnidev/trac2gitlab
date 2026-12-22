package utils

import (
	"regexp"
	"strings"
)

// reEscapedLink matches the links a ! escapes in Trac, wherever the ! stands:
// ![[Page|label]] and macros, ![scheme:target label], ![hash], and the bare
// forms that a rule here or GitLab itself would turn into a link. The other bare
// forms, such as !ticket:3, are left out by the rules for them. It also matches
// the text EscapeLinks makes of them. An optional parenthesis after a bracket is
// what Markdown takes for the target of an image. URLs and link targets match
// too, without a leading !, so nothing inside them is taken for an escape.
var reEscapedLink = regexp.MustCompile(`(?i)\]\([^)\n]*\)|\b[a-z][\w+.-]*://[^\s<>"\]|]+|!(?:` +
	`\\?(?:\[\[(?:[^\]\n]|\][^\](\n])+\]\]` +
	`|\[[a-z][\w+.-]*\\?:(?:"[^"\n]*"|'[^'\n]*')?[^\]\n]*\]` +
	`|\[[0-9a-f]{6,40}\])\(?` +
	`|\\?#\d+` +
	`|[a-z][\w+.-]*\\?://[^\s<>"\])|]+` +
	`|mailto:[^\s<>"\])|]+` +
	`|wiki:(?:"[^"\n]*"|'[^'\n]*')` +
	`|changeset:\w+)`)

// keepEscapedLinks takes escaped links out of Trac text, so no rule converts
// them. The ! stays. A parenthesis after the link would make it an image in
// Markdown, so its bracket then gets a backslash.
func keepEscapedLinks(text string, code *codeStore) string {
	return reEscapedLink.ReplaceAllStringFunc(text, func(m string) string {
		if m[0] != '!' {
			return m
		}
		link, paren := strings.CutSuffix(m, "](")
		if !paren {
			return code.keep(code.restore(m))
		}
		return code.keep(code.restore(`!\`+strings.TrimPrefix(link, "!")+"]")) + "("
	})
}

// OutsideEscapes is OutsideCode for the import: it also leaves links escaped in
// Trac as they are. An image, ![label](target), is no escaped link.
func OutsideEscapes(text string, fn func(string) string) string {
	if !strings.Contains(text, "!") {
		return OutsideCode(text, fn)
	}
	text, code := hideCode(text)
	text = reEscapedLink.ReplaceAllStringFunc(text, func(m string) string {
		if !isEscaped(m) {
			return m
		}
		return code.keep(code.restore(m))
	})
	return code.restore(fn(text))
}

// reGitLabLink finds what GitLab links inside an escaped link: URLs, #N, and
// email addresses or users. An optional backslash already prevents it.
var reGitLabLink = regexp.MustCompile(`\\?(?:://|#\d|@)`)

// EscapeLinks adds the backslashes that keep GitLab from linking an escaped
// link on its own. They do not show. A second run changes nothing.
func EscapeLinks(text string) string {
	if !strings.Contains(text, "!") {
		return text
	}
	return OutsideCode(text, func(s string) string {
		return reEscapedLink.ReplaceAllStringFunc(s, func(m string) string {
			if !isEscaped(m) {
				return m
			}
			return reGitLabLink.ReplaceAllStringFunc(m, func(link string) string {
				return `\` + strings.TrimPrefix(link, `\`)
			})
		})
	})
}

// isEscaped tells an escaped link from the other matches of reEscapedLink:
// URLs, link targets, and images, which end in a parenthesis.
func isEscaped(m string) bool {
	return m[0] == '!' && (!strings.HasSuffix(m, "](") || m[1] == '\\')
}
