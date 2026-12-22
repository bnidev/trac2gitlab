package utils

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	reFenceOpen  = regexp.MustCompile("^\\s*(`{3,})[^`]*$")
	reInlineSpan = regexp.MustCompile("``[^\\n]+?``|`[^`\\n]+`")
	reCodeMark   = regexp.MustCompile("\x01(\\d+)\x01")
)

// codeStore swaps code for markers, which no text rule matches, and back.
// Trac text cannot contain \x01: it is not a valid XML character.
type codeStore []string

func (c *codeStore) keep(code string) string {
	*c = append(*c, code)
	return fmt.Sprintf("\x01%d\x01", len(*c)-1)
}

func (c *codeStore) restore(text string) string { return c.restoreFrom(text, 0) }

// restoreFrom puts back the code kept since the store held first entries.
func (c *codeStore) restoreFrom(text string, first int) string {
	return reCodeMark.ReplaceAllStringFunc(text, func(m string) string {
		i, err := strconv.Atoi(strings.Trim(m, "\x01"))
		if err != nil || i < first || i >= len(*c) {
			return m
		}
		return (*c)[i]
	})
}

// OutsideCode applies fn to Markdown text and leaves fenced blocks and inline
// code exactly as they are. An unclosed fence reaches to the end of the text.
func OutsideCode(text string, fn func(string) string) string {
	text, code := hideCode(text)
	return code.restore(fn(text))
}

// hideCode swaps the code in Markdown text for markers.
func hideCode(text string) (string, codeStore) {
	var code codeStore
	if !strings.Contains(text, "`") {
		return text, code
	}
	var out []string
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		open := reFenceOpen.FindStringSubmatch(lines[i])
		if open == nil {
			out = append(out, lines[i])
			continue
		}
		end := i + 1
		for end < len(lines) && !closesFence(lines[end], len(open[1])) {
			end++
		}
		end = min(end, len(lines)-1)
		out = append(out, code.keep(strings.Join(lines[i:end+1], "\n")))
		i = end
	}
	text = reInlineSpan.ReplaceAllStringFunc(strings.Join(out, "\n"), code.keep)
	return text, code
}

func closesFence(line string, length int) bool {
	line = strings.TrimSpace(line)
	return len(line) >= length && strings.Trim(line, "`") == ""
}
