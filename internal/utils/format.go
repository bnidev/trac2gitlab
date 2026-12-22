package utils

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// TracToMarkdown converts Trac wiki text to GitLab Markdown. It drops the
// warnings; exports use ConvertTracToMarkdown so they are reported.
func TracToMarkdown(input string) string {
	out, _ := ConvertTracToMarkdown(input)
	return out
}

// ConvertTracToMarkdown converts Trac wiki text to GitLab Markdown. The
// warnings name what could not be converted exactly; that text is kept as it
// is, never dropped.
func ConvertTracToMarkdown(input string) (string, []string) {
	var warnings []string
	warn := func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	}

	// Code is taken out first, so no rule below can change it.
	// Multiline code blocks: {{{#!lang\n...\n}}}, closed or unclosed.
	// #!div and #!span blocks only wrap wiki text: the wrapper goes, the text
	// stays and is converted like the rest.
	input = unwrapBlocks(input, warn)
	var code codeStore
	input = convertCodeBlocks(input, code.keep)
	blocks := len(code)
	// A fence only works on a line of its own.
	input = reBlockIndent.ReplaceAllString(input, "$1")
	input = reBlockBefore.ReplaceAllString(input, "$1\n$2")
	input = reBlockAfter.ReplaceAllString(input, "$1\n$2")

	// Inline code: {{{code}}} and `code` (not multiline)
	input = reInlineCode.ReplaceAllStringFunc(input, func(m string) string {
		if m[0] == '`' {
			return code.keep(m)
		}
		span := strings.TrimSuffix(strings.TrimPrefix(m, "{{{"), "}}}")
		if strings.Contains(span, "`") {
			return code.keep("`` " + span + " ``")
		}
		return code.keep("`" + span + "`")
	})

	// A leading ! is Trac's escape: the link or macro after it stays text.
	input = keepEscapedLinks(input, &code)

	warnMacros(input, code.restore, warn)

	// [[TOC]] and [[PageOutline]] → GitLab's table of contents. Kept aside, so
	// the link rule below does not take [[_TOC_]] for a page.
	input = convertTableOfContents(input, code.keep, warn)

	// URLs and other link targets are not formatted.
	input = keepLinkTargets(input, &code)

	// Bars in a link label or after a ! part no table cells.
	input = keepRowBars(input, &code)

	input = convertHeadings(input, warn)

	// Font styles
	input = regexp.MustCompile(`'''''(.*?)'''''`).ReplaceAllString(input, `***$1***`) // bold+italic
	input = regexp.MustCompile(`'''(.*?)'''`).ReplaceAllString(input, `**$1**`)       // bold
	input = regexp.MustCompile(`''(.*?)''`).ReplaceAllString(input, `*$1*`)           // italic

	// underline, subscript, superscript
	input = regexp.MustCompile(`__([^_]+)__`).ReplaceAllString(input, `<u>$1</u>`)
	input = regexp.MustCompile(`\^([^^]+)\^`).ReplaceAllString(input, `<sup>$1</sup>`)
	input = regexp.MustCompile(`,,([^,]+),,`).ReplaceAllString(input, `<sub>$1</sub>`)

	// Definition lists: term:: definition. Before line breaks, which would part
	// a line, and before lists, which can be part of a definition.
	input = convertDefinitions(input, &code, blocks)

	// Line breaks. A table row stays on one line, so it gets <br>.
	input = reTableRow.ReplaceAllStringFunc(input, func(row string) string {
		return strings.NewReplacer("[[BR]]", "<br>", "[[br]]", "<br>").Replace(row)
	})
	input = strings.ReplaceAll(input, "[[BR]]", "  \n")
	input = strings.ReplaceAll(input, "[[br]]", "  \n")

	// Horizontal rule
	input = regexp.MustCompile(`(?m)^----\s*$`).ReplaceAllString(input, `---`)

	// [[http://url|label]], [[ticket:3|label]], [[source:trunk]]: before the next
	// rule, which would match inside the double brackets.
	input = convertSchemeLinks(input, code.restore, warn)

	// External links: [http://url Label]
	input = regexp.MustCompile(`\[(https?://[^\s\]]+)\s+([^\]]+)\]`).ReplaceAllString(input, `[$2]($1)`)

	// Wiki links: [[wiki:Page|Label]] before [wiki:Page Label], which would
	// match inside the double brackets.
	input = reWikiDoubleLink.ReplaceAllStringFunc(input, func(m string) string {
		parts := reWikiDoubleLink.FindStringSubmatch(m)
		return wikiLink(parts[1], parts[2])
	})
	input = reWikiLink.ReplaceAllStringFunc(input, func(m string) string {
		parts := reWikiLink.FindStringSubmatch(m)
		return wikiLink(parts[1], parts[2])
	})

	// Trac inline links/anchors: [[Page]], [[Page|label]], [[#anchor|label]].
	// Macros like [[Image(...)]] are left for the importer (they need URLs).
	input = convertTracLinks(input)

	// Lists: * item, - item, 1. item, a. item, i. item, nested by indentation.
	input = convertLists(input, code.keep)

	// Blockquotes: > or indented. An indented table row is left for the table rule.
	input = reIndented.ReplaceAllStringFunc(input, func(line string) string {
		if reTableRow.MatchString(line) {
			return line
		}
		return reIndented.ReplaceAllString(line, "> $1")
	})

	// Tables: ||cell||cell|| (after inline conversions so cells are markdown).
	// Inline code comes back inside the cells: a || in it does not part them.
	input = convertTables(input, func(cell string) string { return code.cellText(cell, blocks) })

	return code.restoreFrom(input, 0), warnings
}

var (
	reCodeClosed = regexp.MustCompile(`(?s){{{\s*(?:#!(\w+))?\s*\n(.*?)\n\s*}}}`)
	reCodeOpen   = regexp.MustCompile(`(?s){{{\s*(?:#!(\w+))?\s*\n(.*)$`)
	reInlineCode = regexp.MustCompile("{{{[^\n]+?}*}}}|`[^`\n]+`")
	// A block marker with text or indentation on its line.
	reBlockIndent  = regexp.MustCompile("(?m)^[ \t]+(\x01\\d+\x01)")
	reBlockBefore  = regexp.MustCompile("([^\\s])[ \t]*(\x01\\d+\x01)")
	reBlockAfter   = regexp.MustCompile("(\x01\\d+\x01)[ \t]*([^\\s])")
	reTracLink     = regexp.MustCompile(`\[\[([^\]()|]+)(?:\|([^\]]+))?\]\]`)
	reIndented     = regexp.MustCompile(`(?m)^ {2,}(.+)$`)
	reTracEscape   = regexp.MustCompile(`(^|\s|<br>)!(\w[\w-]*:?)`)
	reListItem     = regexp.MustCompile(`^( *)([*-]|\d+\.|[a-zA-Z]\.|[ivxIVX]{1,5}\.)[ \t]+(.*)$`)
	reLetterMarker = regexp.MustCompile(`^[a-zA-Z]+\.$`)
	// As in Trac, a line that starts with || is a table row. The bars at its end
	// are optional; a backslash right after them continues the row.
	reTableRow    = regexp.MustCompile(`(?m)^[ \t]*\|\|.*$`)
	reTableRowEnd = regexp.MustCompile(`\|\|=?\s*(\\?)$`)
	// {{{#!name args}}} opening a block, on one line or with #!name on the next.
	reWrapperOpen   = regexp.MustCompile(`^\s*{{{\s*#!(\w+)((?:\s.*)?)$`)
	reProcessorLine = regexp.MustCompile(`^\s*#!(\w+)((?:\s.*)?)$`)
	reMacro         = regexp.MustCompile(`!?\[\[([\w/+.-]+)\??(\(.*?\))?\]\]`)
	reTOCMacro      = regexp.MustCompile(`\[\[(TOC|PageOutline)(?:\(([^)]*)\))?\]\]`)
	// = Heading =, with optional closing equals signs and an explicit anchor.
	reHeading      = regexp.MustCompile(`(?m)^(={1,6})[ \t]*(.+?)[ \t]*(\r?)$`)
	reHeadingBreak = regexp.MustCompile(`[ \t]*(?:\[\[(?:BR|br)\]\][ \t]*)+`)
	// The same with indentation. As in Trac, it needs a space after the equals
	// signs.
	reIndentedHeading = regexp.MustCompile(`(?m)^[ \t]+(={1,6})[ \t]+(\S.*?)[ \t]*(\r?)$`)
	// As in Trac, an anchor does not start with a digit: that is a ticket.
	reHeadingAnchor = regexp.MustCompile(`(?:[ \t]+|=)(#[\pL_:][\pL\pN_:.-]*)$`)
)

// convertHeadings rewrites = Heading = as # Heading. The closing equals signs
// are optional in Trac. GitLab makes its own anchors, so an explicit Trac anchor
// (== Heading == #anchor) is dropped with a warning. A line break would end a
// Markdown heading, so [[BR]] becomes a space, as in Trac.
func convertHeadings(input string, warn func(string, ...any)) string {
	for _, heading := range []*regexp.Regexp{reHeading, reIndentedHeading} {
		input = heading.ReplaceAllStringFunc(input, func(m string) string {
			parts := heading.FindStringSubmatch(m)
			text := parts[2]
			if a := reHeadingAnchor.FindStringSubmatch(text); a != nil {
				warn("heading anchor %q dropped: GitLab makes its own anchors", a[1])
				text = strings.TrimSuffix(text, a[0])
			}
			text = strings.TrimSpace(reHeadingBreak.ReplaceAllString(text, " "))
			if title := strings.TrimSpace(strings.TrimRight(text, "= \t")); title != "" {
				text = title
			}
			return strings.Repeat("#", len(parts[1])) + " " + text + parts[3]
		})
	}
	return input
}

// convertLists rewrites Trac list items as Markdown ones. Trac nests items by
// their indentation; Markdown needs a nested item indented to the text of its
// parent. Ordered items of any kind (1., a., i.) become 1. A letter or roman
// marker counts only when indented, so prose such as "a. b" stays as it is.
// The marker and its indentation are kept aside, so the blockquote rule does
// not take an indented item for a quote.
func convertLists(input string, keep func(string) string) string {
	type level struct{ indent, width int }
	var stack []level
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		m := reListItem.FindStringSubmatch(line)
		indent := 0
		if m != nil {
			indent = len(m[1])
		}
		if m == nil || (indent == 0 && reLetterMarker.MatchString(m[2])) {
			stack = stack[:0]
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		prefix := 0
		for _, l := range stack {
			prefix += l.width
		}
		marker := "1."
		if m[2] == "*" || m[2] == "-" {
			marker = "*"
		}
		stack = append(stack, level{indent: indent, width: len(marker) + 1})
		lines[i] = keep(strings.Repeat(" ", prefix)+marker+" ") + m[3]
	}
	return strings.Join(lines, "\n")
}

// convertTableOfContents rewrites [[TOC]] and [[PageOutline]] as [[_TOC_]].
// GitLab's table of contents takes no options, so PageOutline options (levels,
// title, inline) and TOC options (depth=2, heading=...) are dropped with a
// warning. [[TOC(PageA, PageB)]] lists other pages, which GitLab cannot do, so
// it is kept with a warning.
func convertTableOfContents(input string, keep func(string) string, warn func(string, ...any)) string {
	return reTOCMacro.ReplaceAllStringFunc(input, func(m string) string {
		parts := reTOCMacro.FindStringSubmatch(m)
		args := strings.TrimSpace(parts[2])
		switch {
		case args == "":
		case parts[1] == "PageOutline" || onlyTOCOptions(args):
			warn("%s options dropped: GitLab's table of contents takes none", m)
		default:
			warn("%s kept: GitLab's table of contents cannot list other pages", m)
			return m
		}
		return keep("[[_TOC_]]")
	})
}

// linkedMacros are the macros of a plain Trac that also work without
// parentheses, where they look like a link to a page.
var linkedMacros = []string{
	"InterTrac", "InterWiki", "KnownMimeTypes", "MacroList", "RecentChanges",
	"RepositoryIndex", "TicketQuery", "TitleIndex", "TracAdminHelp", "TracGuideToc", "TracIni",
}

// warnMacros reports the macros no rule converts: [[Name(args)]] is kept, and a
// macro without parentheses becomes a page link. The tables of contents have
// warnings of their own, and the importer resolves [[Image(...)]]. A leading !
// is Trac's escape: that text is no macro.
func warnMacros(input string, restore func(string) string, warn func(string, ...any)) {
	for _, m := range reMacro.FindAllStringSubmatch(input, -1) {
		name, args := m[1], m[2]
		switch {
		case m[0][0] == '!' || name == "Image" || name == "TOC" || name == "PageOutline":
		case args != "":
			warn("%s kept: this Trac macro has no Markdown form", restore(m[0]))
		case slices.Contains(linkedMacros, name):
			warn("%s changed to a page link: this Trac macro has no Markdown form", m[0])
		}
	}
}

// tocFlags are the TocMacro flags that only change how the current page's TOC
// looks. Like Trac's parse_args, a name=value argument is a keyword option
// (heading=, depth=, or one the macro ignores), never a page name. from= reads
// a page list from another page, titleindex and sectionindex list other pages,
// and nofloat renders nothing, so those count as page arguments and the macro
// is kept.
var (
	tocFlags     = []string{"noheading", "inline", "notitle", "reverse", "nonumbering"}
	reTOCKeyword = regexp.MustCompile(`^([A-Za-z_]\w*)=`)
)

// onlyTOCOptions reports whether every argument of a [[TOC(...)]] is a TocMacro
// option for the current page's TOC.
func onlyTOCOptions(args string) bool {
	for _, arg := range strings.Split(args, ",") {
		arg = strings.TrimSpace(arg)
		if arg == "" || slices.Contains(tocFlags, arg) {
			continue
		}
		if kw := reTOCKeyword.FindStringSubmatch(arg); kw == nil || kw[1] == "from" {
			return false
		}
	}
	return true
}

// wrapperGone marks a line of a removed block wrapper. NUL is not valid in
// Trac text, which comes over XML-RPC.
const wrapperGone = "\x00"

// unwrapBlocks removes {{{#!div ...}}} and {{{#!span ...}}} wrappers and keeps
// their content. Their attributes (style, class) have no Markdown form and are
// dropped with a warning. Blocks are counted line by line, so code and other
// blocks inside a wrapper, and wrappers inside code, stay as they are.
// {{{#!CommitTicketReference ...}}}, which Trac's commit updater writes, holds a
// commit message: its attributes repeat the link before it. Another block with
// attributes, such as {{{#!td style="..."}}}, is kept with a warning.
func unwrapBlocks(input string, warn func(string, ...any)) string {
	if !strings.Contains(input, "#!") {
		return input
	}
	const (
		wrapper = iota
		code
	)
	var stack []int
	lines := strings.Split(input, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSuffix(lines[i], "\r")
		inCode := slices.Contains(stack, code)
		name, attrs, next := "", "", i
		if m := reWrapperOpen.FindStringSubmatch(line); m != nil {
			name, attrs = m[1], m[2]
		} else if strings.TrimSpace(line) == "{{{" && i+1 < len(lines) {
			if m := reProcessorLine.FindStringSubmatch(strings.TrimSuffix(lines[i+1], "\r")); m != nil {
				name, attrs, next = m[1], m[2], i+1
			}
		}
		if strings.Contains(attrs, "}}}") {
			name = "" // a one-line block: {{{#!div text}}}
		}
		switch {
		case name != "" && !inCode && (name == "div" || name == "span" || name == commitBlock):
			if attrs = strings.TrimSpace(attrs); attrs != "" && name != commitBlock {
				warn("#!%s attributes dropped, content kept: %s", name, attrs)
			}
			for ; i <= next; i++ {
				lines[i] = wrapperGone
			}
			i--
			stack = append(stack, wrapper)
		case name != "" && strings.TrimSpace(attrs) != "" && !inCode:
			warn("{{{#!%s%s block kept as it is: it has no Markdown form", name, attrs)
			stack = append(stack, code)
		case strings.HasPrefix(strings.TrimSpace(line), "}}}") && len(stack) > 0:
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top == wrapper {
				if rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "}}}")); rest != "" {
					lines[i] = rest
				} else {
					lines[i] = wrapperGone
				}
			}
		case opensBlock(line):
			stack = append(stack, code)
		}
	}
	return dropWrapperLines(lines)
}

const commitBlock = "CommitTicketReference"

var (
	reCommitBlock  = regexp.MustCompile(`(?s)^(.*?)\n[ \t]*{{{\s*#!` + commitBlock + `[^\n]*\n(.*)\n[ \t]*}}}\s*$`)
	reCommitFenced = regexp.MustCompile("(?s)^(.*?)\n[ \t]*`{3,}\n#!" + commitBlock + "[^\n]*\n(.*)\n[ \t]*`{3,}\\s*$")
)

// UnwrapCommitBlock gives a comment of Trac's commit updater, as an older export
// wrote it, the form of a new one. It kept the block around the message: with a
// converted message, or in a fence with the Trac text.
func UnwrapCommitBlock(text string) string {
	if m := reCommitBlock.FindStringSubmatch(text); m != nil {
		return m[1] + "\n\n" + m[2]
	}
	if m := reCommitFenced.FindStringSubmatch(text); m != nil {
		return m[1] + "\n\n" + TracToMarkdown(m[2])
	}
	return text
}

// opensBlock reports whether a {{{ on the line is left open at its end.
func opensBlock(line string) bool {
	open := strings.LastIndex(line, "{{{")
	return open >= 0 && !strings.Contains(line[open:], "}}}")
}

// dropWrapperLines removes the lines of removed wrappers. One becomes a blank
// line where it parted two blocks of text, so they do not run together.
func dropWrapperLines(lines []string) string {
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if line != wrapperGone {
			out = append(out, line)
			continue
		}
		atEdge := len(out) == 0 || i == len(lines)-1
		if atEdge || isBlank(out[len(out)-1]) || isBlank(lines[i+1]) || lines[i+1] == wrapperGone {
			continue
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

func isBlank(line string) bool { return strings.TrimSpace(line) == "" }

// convertCodeBlocks turns Trac {{{ ... }}} blocks into fenced code. Trac emits
// code to the end of the page when the block is never closed, so the unclosed
// form is handled too.
func convertCodeBlocks(input string, keep func(string) string) string {
	input = reCodeClosed.ReplaceAllStringFunc(input, func(m string) string {
		parts := reCodeClosed.FindStringSubmatch(m)
		return keep(codeFence(parts[1], parts[2]))
	})
	return reCodeOpen.ReplaceAllStringFunc(input, func(m string) string {
		parts := reCodeOpen.FindStringSubmatch(m)
		return keep(codeFence(parts[1], parts[2]))
	})
}

func codeFence(lang, code string) string {
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + code + "\n" + fence
}

// convertTracLinks rewrites [[Page]], [[Page|label]] and [[#anchor|label]].
// The character class excludes parentheses, so [[Macro(...)]] is left alone.
func convertTracLinks(input string) string {
	return reTracLink.ReplaceAllStringFunc(input, func(m string) string {
		parts := reTracLink.FindStringSubmatch(m)
		target := strings.TrimSpace(parts[1])
		label := strings.TrimSpace(parts[2])
		if label == "" {
			label = target
		}
		if strings.HasPrefix(target, "#") {
			return "[" + label + "](" + target + ")"
		}
		// [[Page#section]] is a wiki link; [[ticket:3#comment:1]] is not.
		if strings.Contains(target, "#") && !strings.Contains(target, ":") {
			return wikiLink(target, label)
		}
		return "[" + label + "](" + target + ".md)"
	})
}

// Trac takes double or single quotes around a page name.
var (
	reWikiLink       = regexp.MustCompile(`\[wiki:("[^"\n]+"|'[^'\n]+'|[^\s\]]+)(?:\s+([^\]]+))?\]`)
	reWikiDoubleLink = regexp.MustCompile(`\[\[wiki:("[^"\n]+"|'[^'\n]+'|[^\]|\n]+)\s*(?:\|([^\]]*))?\]\]`)
)

// wikiLink returns the Markdown link for a Trac wiki target: [Label](Page.md),
// or [Label](<Page Name.md#section>) for a quoted name, a section, or a name
// that is only a valid or clear link target in angle brackets. The importer
// points it at the GitLab page.
func wikiLink(target, label string) string {
	target = strings.TrimSpace(target)
	quoted := len(target) > 2 && (target[0] == '"' || target[0] == '\'') && target[len(target)-1] == target[0]
	if quoted {
		target = target[1 : len(target)-1]
	}
	if label = strings.TrimSpace(label); label == "" {
		label = target
	}
	if !quoted && !strings.ContainsAny(target, "#: ()") {
		return "[" + label + "](" + target + ".md)"
	}
	page, section, found := strings.Cut(target, "#")
	if page = strings.TrimSpace(page); page != "" {
		page += ".md"
	}
	if found {
		page += "#" + section
	}
	return "[" + label + "](<" + page + ">)"
}

type tableCell struct {
	text   string
	header bool
}

// convertTables rewrites runs of ||...|| rows as GitHub-flavoured tables. GitLab
// takes a table right after a quote or list item for a part of its text, and text
// right after a table for a row, so blank lines part them. Lines inside a fenced
// code block are left untouched. restore puts the inline code back into a cell and
// escapes its bars.
func convertTables(input string, restore func(string) string) string {
	lines := strings.Split(input, "\n")
	var out []string
	inFence := false
	for i := 0; i < len(lines); {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
			inFence = !inFence
			out = append(out, lines[i])
			i++
			continue
		}
		if inFence || !reTableRow.MatchString(lines[i]) {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i
		for j < len(lines) && reTableRow.MatchString(lines[j]) {
			j++
		}
		if len(out) > 0 && !isBlank(out[len(out)-1]) {
			out = append(out, "")
		}
		out = append(out, renderTable(joinTableRows(lines[i:j]), restore)...)
		if j < len(lines) && !isBlank(lines[j]) {
			out = append(out, "")
		}
		i = j
	}
	return strings.Join(out, "\n")
}

// joinTableRows takes the bars off the end of the rows and puts a row that is
// continued with a backslash together with the next one.
func joinTableRows(lines []string) []string {
	var rows []string
	continued := false
	for _, line := range lines {
		row, next := strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t"), false
		if end := reTableRowEnd.FindStringSubmatchIndex(row); end != nil {
			row, next = row[:end[0]], end[2] < end[3]
		}
		if continued {
			rows[len(rows)-1] += "||" + strings.TrimPrefix(row, "||")
		} else {
			rows = append(rows, row)
		}
		continued = next
	}
	return rows
}

func renderTable(rows []string, restore func(string) string) []string {
	parsed := make([][]tableCell, 0, len(rows))
	cols := 0
	for _, r := range rows {
		cells := parseTableRow(r)
		parsed = append(parsed, cells)
		if len(cells) > cols {
			cols = len(cells)
		}
	}
	out := make([]string, 0, len(parsed)+1)
	for ri, cells := range parsed {
		var b strings.Builder
		b.WriteString("|")
		for c := 0; c < cols; c++ {
			text, header := "", false
			if c < len(cells) {
				text, header = cells[c].text, cells[c].header
			}
			text = restore(text)
			if header && ri > 0 {
				text = "**" + text + "**"
			}
			b.WriteString(" " + text + " |")
		}
		out = append(out, b.String())
		if ri == 0 {
			var s strings.Builder
			s.WriteString("|")
			for c := 0; c < cols; c++ {
				s.WriteString(" --- |")
			}
			out = append(out, s.String())
		}
	}
	return out
}

// parseTableRow splits a row without the bars at its end into cells.
func parseTableRow(row string) []tableCell {
	parts := strings.Split(strings.TrimPrefix(row, "||"), "||")
	cells := make([]tableCell, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		header := false
		if strings.HasPrefix(p, "=") {
			header = true
			p = strings.TrimSpace(strings.Trim(p, "="))
		}
		// !WikiWord. Not !wiki:Page: without the ! the import would link it.
		p = reTracEscape.ReplaceAllStringFunc(p, func(m string) string {
			if strings.HasSuffix(m, ":") {
				return m
			}
			return strings.Replace(m, "!", "", 1)
		})
		cells = append(cells, tableCell{text: p, header: header})
	}
	return cells
}

func ParseTracTime(val any) (*time.Time, error) {
	switch t := val.(type) {
	case int64:
		if t == 0 {
			return nil, nil
		}
		parsed := time.Unix(t, 0).UTC()
		return &parsed, nil
	case int:
		if t == 0 {
			return nil, nil
		}
		parsed := time.Unix(int64(t), 0).UTC()
		return &parsed, nil
	case string:
		if t == "" {
			return nil, nil
		}
		parsed, err := time.Parse("2006-01-02T15:04:05", t)
		if err != nil {
			return nil, err
		}
		return &parsed, nil
	case time.Time:
		return &t, nil
	default:
		return nil, fmt.Errorf("unknown time format: %T", t)
	}
}

func ParseRequiredTracTime(val any) (time.Time, error) {
	t, err := ParseTracTime(val)
	if err != nil {
		return time.Time{}, err
	}
	if t == nil {
		return time.Time{}, fmt.Errorf("required time value is missing or zero")
	}
	return *t, nil
}

func ToInt64(v any) (int64, bool) {
	switch t := v.(type) {
	case int64:
		return t, true
	case int32:
		return int64(t), true
	case float64:
		return int64(t), true
	case int:
		return int64(t), true
	default:
		return 0, false
	}
}

func GetString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func GetInt64(v any) int64 {
	switch i := v.(type) {
	case int64:
		return i
	case int:
		return int64(i)
	case float64:
		return int64(i)
	default:
		return 0
	}
}

func GetBool(v any) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func GetInt(v any) int {
	if v == nil {
		return 0
	}
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func GetStringSlice(v any) []string {
	if arr, ok := v.([]any); ok {
		result := make([]string, 0, len(arr))
		for _, item := range arr {
			if str, ok := item.(string); ok {
				result = append(result, str)
			}
		}
		return result
	}
	return nil
}
