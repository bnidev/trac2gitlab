package utils

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	// term:: text. As in Trac, the line is indented, and :: ends the term only
	// before a space or the end of the line, so std::vector is no term.
	reDefinition = regexp.MustCompile(`^\s+(\S|\S.*?[^:])::(?:\s+(.*))?$`)
	// Rows of a table and quotes are no part of a definition list. Headings are
	// converted before, and are not indented any more.
	reNoDefinition = regexp.MustCompile(`^\s*(?:\|\||>)`)
	reMarkerLine   = regexp.MustCompile("^\\s*\x01(\\d+)\x01\\s*$")
	reCodeLine     = regexp.MustCompile(`\n([^\n])`)
)

// convertDefinitions rewrites Trac definition lists as GitLab description lists:
//
//	term
//	: text
//	  more text
//
// The indented lines and code blocks after a term belong to its text. GitLab
// takes a line right before a term, or right after the text, for a part of it,
// so blank lines part them. Code blocks are the first blocks entries of code.
func convertDefinitions(input string, code *codeStore, blocks int) string {
	if !strings.Contains(input, "::") {
		return input
	}
	lines := strings.Split(input, "\n")
	var out []string
	for i := 0; i < len(lines); {
		term, text, ok := parseDefinition(lines[i])
		if !ok {
			out = append(out, lines[i])
			i++
			continue
		}
		var body []string
		for i++; i < len(lines) && continuesDefinition(lines[i], blocks); i++ {
			body = append(body, lines[i])
		}
		if len(out) > 0 && !isBlank(out[len(out)-1]) {
			out = append(out, "")
		}
		out = append(out, term)
		out = append(out, definitionText(text, body, code, blocks)...)
		if i < len(lines) && !isBlank(lines[i]) {
			out = append(out, "")
		}
	}
	return strings.Join(out, "\n")
}

func parseDefinition(line string) (term, text string, ok bool) {
	m := reDefinition.FindStringSubmatch(line)
	if m == nil || reNoDefinition.MatchString(line) || reListItem.MatchString(" "+strings.TrimSpace(line)) {
		return "", "", false
	}
	return strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), true
}

// continuesDefinition reports whether a line after a term belongs to its text.
func continuesDefinition(line string, blocks int) bool {
	if _, ok := codeBlock(line, blocks); ok {
		return true
	}
	if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") || reNoDefinition.MatchString(line) {
		return false
	}
	_, _, isTerm := parseDefinition(line)
	return !isTerm
}

// definitionText returns the text of a term, indented as GitLab needs it. The
// indentation is kept aside, so the blockquote rule does not see it.
func definitionText(text string, body []string, code *codeStore, blocks int) []string {
	for len(body) > 0 && isBlank(body[0]) {
		body = body[1:]
	}
	if len(body) > 0 {
		body = strings.Split(convertLists(strings.Join(body, "\n"), code.keep), "\n")
	}
	first := ""
	if len(body) > 0 {
		first = body[0]
	}
	// A code fence only works on a line of its own.
	if _, fence := codeBlock(first, blocks); text != "" || first == "" || fence {
		body = append([]string{text}, body...)
	}
	for i, line := range body {
		if n, ok := codeBlock(line, blocks); ok {
			(*code)[n] = reCodeLine.ReplaceAllString((*code)[n], "\n  $1")
		}
		line = strings.TrimSpace(line)
		switch {
		case i == 0:
			line = strings.TrimSpace(": " + line)
		case line != "":
			line = code.keep("  ") + line
		}
		body[i] = line
	}
	return body
}

// codeBlock returns the entry of the code block that is alone on the line.
func codeBlock(line string, blocks int) (int, bool) {
	m := reMarkerLine.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n < blocks
}
