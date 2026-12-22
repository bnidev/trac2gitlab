package utils

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// reRowBars finds what can hold bars that part no cells. As in Trac, that is
	// a link or macro in double brackets, a link in single brackets with a
	// scheme, a path or an anchor, and bars after a !, Trac's escape. A bracket
	// that is not closed matches nothing. Unlike in Trac, [[ inside double
	// brackets also ends the match, for a [[BR]] after an open bracket.
	reRowBars = regexp.MustCompile(`\[\[(?:[^\[\]\n]|[\[\]][^\[\]\n])+\]\]` +
		`|\[(?:[a-zA-Z][\w+.-]*:(?:"[^"\n]+"|'[^'\n]+')?|=?#|[/?]|\.\.?[/?#\s])[^\]\n]*\]` +
		`|!=?(?:\|\|)+=?`)
	reMacroCall = regexp.MustCompile(`^\[\[[\w/+.-]+\??\(.*\)\]\]$`)
	// A bar with the backslashes before it.
	reSlashBar    = regexp.MustCompile(`\\*\|`)
	rePunctuation = regexp.MustCompile("[!-/:-@\\[-`{-~]")
)

// keepRowBars takes the bars that part no cells out of the table rows, so the
// rows are not split there. The bar between the target and the label of a link
// stays for the link rules. An escaped bar keeps its ! until cellText.
func keepRowBars(input string, code *codeStore) string {
	return reTableRow.ReplaceAllStringFunc(input, func(row string) string {
		return reRowBars.ReplaceAllStringFunc(row, func(m string) string {
			if m[0] == '!' {
				return code.keep(m)
			}
			if !strings.Contains(m, "||") {
				return m
			}
			// The end of the link can be inside something kept before.
			if text := code.restore(m); strings.Contains(text, "![") || strings.Contains(text, "[[_TOC_]]") {
				return m
			}
			target := ""
			if strings.HasPrefix(m, "[[") && !reMacroCall.MatchString(m) {
				i := strings.Index(m, "|") + 1
				target, m = m[:i], m[i:]
			}
			return target + strings.ReplaceAll(m, "|", code.keep("|"))
		})
	})
}

// cellText puts what was kept aside back into a table cell, except for the code
// blocks, which are the first blocks entries. It escapes the bars.
func (c *codeStore) cellText(text string, blocks int) string {
	restore := func(text string, inlineCode bool) string {
		return reCodeMark.ReplaceAllStringFunc(text, func(m string) string {
			kept := c.restoreFrom(m, blocks)
			switch {
			case kept == m || (kept[0] == '`') != inlineCode:
				return m
			case inlineCode:
				return codeInCell(kept)
			case strings.HasPrefix(kept, "!|") || strings.HasPrefix(kept, "!="):
				return kept[1:]
			}
			return kept
		})
	}
	text = reSlashBar.ReplaceAllStringFunc(restore(text, false), func(m string) string {
		slashes := m[:len(m)-1]
		if len(slashes)%2 == 1 {
			slashes += slashes // one more alone would leave the bar unescaped
		}
		return slashes + `\|`
	})
	return restore(text, true)
}

// codeInCell escapes the bars in an inline code span for a table cell. A code
// span in a cell cannot show an odd number of backslashes before a bar: GitLab
// ends the cell there, or drops one. Such code becomes a <code> element. Its
// punctuation is written as entities, so neither GitLab nor the import takes
// anything in it for markup or a reference.
func codeInCell(span string) string {
	for _, m := range reSlashBar.FindAllString(span, -1) {
		if len(m)%2 == 1 {
			continue
		}
		// The spans that ConvertTracToMarkdown writes: `code` or `` code ``.
		code, long := strings.CutPrefix(span, "`` ")
		if long {
			code = strings.TrimSuffix(code, " ``")
		} else {
			code = strings.Trim(span, "`")
		}
		return "<code>" + rePunctuation.ReplaceAllStringFunc(code, func(c string) string {
			return fmt.Sprintf("&#%d;", c[0])
		}) + "</code>"
	}
	return strings.ReplaceAll(span, "|", `\|`)
}
