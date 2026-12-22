package utils

import (
	"reflect"
	"testing"
)

type conversionCase struct {
	in, want string
	warnings int
}

func runConversionCases(t *testing.T, cases map[string]conversionCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, warnings := ConvertTracToMarkdown(tc.in)
			if got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
			if len(warnings) != tc.warnings {
				t.Errorf("warnings = %q, want %d", warnings, tc.warnings)
			}
		})
	}
}

func TestConvertHeadings(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"closing equals":    {in: "= Title =", want: "# Title"},
		"level two":         {in: "== Sub ==", want: "## Sub"},
		"level six":         {in: "====== Deep ======", want: "###### Deep"},
		"no closer":         {in: "== Sub", want: "## Sub"},
		"uneven closer":     {in: "== Sub =", want: "## Sub"},
		"trailing space":    {in: "= Title =  ", want: "# Title"},
		"equals inside":     {in: "= a = b =", want: "# a = b"},
		"windows line":      {in: "= Title =\r\nx", want: "# Title\r\nx"},
		"several":           {in: "= A =\ntext\n== B ==", want: "# A\ntext\n## B"},
		"explicit anchor":   {in: "== Install == #setup", want: "## Install", warnings: 1},
		"anchor no closer":  {in: "== Install #setup", want: "## Install", warnings: 1},
		"hash in title":     {in: "== Issue #12 ==", want: "## Issue #12"},
		"anchor no space":   {in: "== Sub ==#a", want: "## Sub", warnings: 1},
		"ticket at the end": {in: "== Fix #1", want: "## Fix #1"},
		"ticket, closer":    {in: "== Fix == #1", want: "## Fix == #1"},
		"ticket, anchor":    {in: "== Fix #1 == #a", want: "## Fix #1", warnings: 1},
		"ticket, no closer": {in: "== Fix #1 #a", want: "## Fix #1", warnings: 1},
		"ticket range":      {in: "== Fix #1-3", want: "## Fix #1-3"},
		"ticket list":       {in: "== Fix #1,2", want: "## Fix #1,2"},
		"ticket comment":    {in: "== Fix #1#comment:2", want: "## Fix #1#comment:2"},
		"ticket, windows":   {in: "== Fix #1\r\nx", want: "## Fix #1\r\nx"},
		"lone hash":         {in: "== C #", want: "## C #"},
		"not a name":        {in: "== Fix #a/b", want: "## Fix #a/b"},
		"table header cell": {in: "||= a =||", want: "| a |\n| --- |"},
	})
}

// A Markdown heading is one line. Trac shows [[BR]] in a heading as a space.
func TestConvertHeadingLineBreaks(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"middle":              {in: "== one [[BR]] two ==", want: "## one two"},
		"lower case":          {in: "== one [[br]] two ==", want: "## one two"},
		"several":             {in: "== one [[BR]] two [[BR]][[br]] three ==", want: "## one two three"},
		"no spaces":           {in: "== one[[BR]]two ==", want: "## one two"},
		"start":               {in: "== [[BR]] one ==", want: "## one"},
		"end":                 {in: "== one [[BR]] ==", want: "## one"},
		"end, no closer":      {in: "== one [[BR]]", want: "## one"},
		"after the closer":    {in: "== one ==[[BR]]\ntext", want: "## one\ntext"},
		"no closer":           {in: "== one [[BR]] two", want: "## one two"},
		"indented":            {in: "  == one [[BR]] two ==", want: "## one two"},
		"indented, at end":    {in: "  == one == [[BR]]", want: "## one"},
		"anchor":              {in: "== one [[BR]] two == #a", want: "## one two", warnings: 1},
		"indented, anchor":    {in: " == one [[BR]] two == #a", want: "## one two", warnings: 1},
		"ticket before it":    {in: "== Fix #12 [[BR]]", want: "## Fix #12"},
		"inline code":         {in: "== `a[[BR]]b` {{{c[[BR]]d}}} ==", want: "## `a[[BR]]b` `c[[BR]]d`"},
		"escaped":             {in: "== one ![[BR]] two ==", want: "## one ![[BR]] two"},
		"bold":                {in: "== '''a[[BR]]b''' ==", want: "## **a b**"},
		"windows lines":       {in: "== one [[BR]] two ==\r\nx[[BR]]y\r\n", want: "## one two\r\nx  \ny\r\n"},
		"windows, at the end": {in: "== one ==[[BR]]\r\nx", want: "## one\r\nx"},
	})
}

// As in Trac, a heading can be indented. Then it needs whitespace after the
// equals signs.
func TestConvertIndentedHeadings(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"one space":          {in: " == Sub ==", want: "## Sub"},
		"several spaces":     {in: "     = Title =", want: "# Title"},
		"tab":                {in: "\t==\tSub\t==", want: "## Sub"},
		"no closer":          {in: "  == Sub", want: "## Sub"},
		"number":             {in: "  = 5", want: "# 5"},
		"windows lines":      {in: "a\r\n  == Sub ==\r\nb\r\n", want: "a\r\n## Sub\r\nb\r\n"},
		"anchor":             {in: "  == Sub == #a-1", want: "## Sub", warnings: 1},
		"anchor no closer":   {in: " == Sub #a", want: "## Sub", warnings: 1},
		"anchor no space":    {in: "  == Sub ==#a", want: "## Sub", warnings: 1},
		"ticket at the end":  {in: "  == Fix #12", want: "## Fix #12"},
		"ticket in title":    {in: "  == Fix #12 ==", want: "## Fix #12"},
		"inline code":        {in: "  == `a = b` {{{c}}} ==", want: "## `a = b` `c`"},
		"link":               {in: "  == [http://a.org/x__y__ l] ==", want: "## [l](http://a.org/x__y__)"},
		"double colon":       {in: "  == a:: b ==", want: "## a:: b"},
		"bold":               {in: " == '''b''' ==", want: "## **b**"},
		"after a paragraph":  {in: "a\n  == Sub ==\nb", want: "a\n## Sub\nb"},
		"after a list item":  {in: " * a\n   == Sub ==\n * b", want: "* a\n## Sub\n* b"},
		"after a quote":      {in: "  a\n  == Sub ==\n  b", want: "> a\n## Sub\n> b"},
		"after a definition": {in: " a:: x\n   == Sub ==", want: "a\n: x\n\n## Sub"},
		"after a term":       {in: " a::\n   == Sub ==", want: "a\n:\n\n## Sub"},
		"with contents":      {in: "[[PageOutline]]\n == Sub ==", want: "[[_TOC_]]\n## Sub"},
		"code block":         {in: "{{{\n  == Sub ==\n}}}", want: "```\n  == Sub ==\n```"},
		"indented block":     {in: "  {{{\n  == Sub ==\n  }}}", want: "```\n  == Sub ==\n```"},
		"no space":           {in: "  ==x==\n  =y", want: "> ==x==\n> =y"},
		"only equals":        {in: "  ==", want: "> =="},
		"seven equals":       {in: "  ======= x", want: "> ======= x"},
	})
}

func TestConvertWarningsNamed(t *testing.T) {
	_, warnings := ConvertTracToMarkdown("== Install == #setup")
	want := []string{`heading anchor "#setup" dropped: GitLab makes its own anchors`}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}

func TestConvertNestedLists(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"flat":              {in: " * a\n * b", want: "* a\n* b"},
		"unordered nested":  {in: " * a\n   * b\n     * c\n * d", want: "* a\n  * b\n    * c\n* d"},
		"ordered nested":    {in: " 1. a\n    1. b\n 2. c", want: "1. a\n   1. b\n1. c"},
		"mixed":             {in: " 1. a\n   * b\n   * c\n 2. d", want: "1. a\n   * b\n   * c\n1. d"},
		"bullet in ordered": {in: " * a\n   1. b\n      * c", want: "* a\n  1. b\n     * c"},
		"letters":           {in: " 1. a\n   a. b\n   b. c", want: "1. a\n   1. b\n   1. c"},
		"roman":             {in: " i. a\n ii. b", want: "1. a\n1. b"},
		"column zero":       {in: "* a\n  * b", want: "* a\n  * b"},
		"dedent between":    {in: " * a\n     * b\n   * c", want: "* a\n  * b\n  * c"},
		"blank line resets": {in: " * a\n   * b\n\n   * c", want: "* a\n  * b\n\n* c"},
		"text resets":       {in: " * a\nText\n   * b", want: "* a\nText\n* b"},
		"windows lines":     {in: " * a\r\n   * b\r\n", want: "* a\r\n  * b\r\n"},
		"bold not list":     {in: "**not** a list", want: "**not** a list"},
		"letter in prose":   {in: "a. not a list", want: "a. not a list"},
		"list then quote":   {in: " * a\n\n  quoted", want: "* a\n\n> quoted"},
	})
}

func TestConvertTableOfContents(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"toc":                {in: "[[TOC]]", want: "[[_TOC_]]"},
		"page outline":       {in: "[[PageOutline]]", want: "[[_TOC_]]"},
		"in text":            {in: "= A =\n[[PageOutline]]\ntext", want: "# A\n[[_TOC_]]\ntext"},
		"outline options":    {in: "[[PageOutline(2-3, Contents, inline)]]", want: "[[_TOC_]]", warnings: 1},
		"outline empty args": {in: "[[PageOutline()]]", want: "[[_TOC_]]"},
		"toc page list":      {in: "[[TOC(PageA, PageB)]]", want: "[[TOC(PageA, PageB)]]", warnings: 1},
		"toc depth":          {in: "[[TOC(depth=2)]]", want: "[[_TOC_]]", warnings: 1},
		"toc options":        {in: "[[TOC(heading=Contents, depth=2)]]", want: "[[_TOC_]]", warnings: 1},
		"toc all flags":      {in: "[[TOC(noheading,inline,notitle,reverse,nonumbering,heading=X,depth=1)]]", want: "[[_TOC_]]", warnings: 1},
		"toc title index":    {in: "[[TOC(titleindex, notitle, heading=All pages)]]", want: "[[TOC(titleindex, notitle, heading=All pages)]]", warnings: 1},
		"toc section index":  {in: "[[TOC(sectionindex)]]", want: "[[TOC(sectionindex)]]", warnings: 1},
		"toc from page":      {in: "[[TOC(from=Index)]]", want: "[[TOC(from=Index)]]", warnings: 1},
		"toc spaces":         {in: "[[TOC( depth=3 ,  inline )]]", want: "[[_TOC_]]", warnings: 1},
		"toc empty args":     {in: "[[TOC()]]", want: "[[_TOC_]]"},
		"toc pages and opts": {in: "[[TOC(PageA, depth=2)]]", want: "[[TOC(PageA, depth=2)]]", warnings: 1},
		"toc page glob":      {in: "[[TOC(Guide/*, inline)]]", want: "[[TOC(Guide/*, inline)]]", warnings: 1},
		"toc any keyword":    {in: "[[TOC(Depth=2, to=X)]]", want: "[[_TOC_]]", warnings: 1},
		"toc no float":       {in: "[[TOC(nofloat)]]", want: "[[TOC(nofloat)]]", warnings: 1},
		"other page link":    {in: "[[TOCHelp]]", want: "[TOCHelp](TOCHelp.md)"},
		"in table":           {in: "||[[TOC]]||", want: "| [[_TOC_]] |\n| --- |"},
	})
}

func TestConvertWrapperBlocks(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"div with style": {in: "{{{#!div style=\"color: red\"\n'''Note''' text\n}}}", want: "**Note** text", warnings: 1},
		"div no attrs":   {in: "{{{#!div\ninside\n}}}", want: "inside"},
		"span":           {in: "{{{#!span class=\"x\"\nword\n}}}", want: "word", warnings: 1},
		"processor next line": {
			in: "{{{\n#!div class=\"important\"\ntext\n}}}", want: "text", warnings: 1,
		},
		"paragraphs kept apart": {
			in:   "before\n{{{#!div style=\"a\"\ninside\n}}}\nafter",
			want: "before\n\ninside\n\nafter", warnings: 1,
		},
		"blank lines not doubled": {
			in:   "before\n\n{{{#!div\n\ninside\n\n}}}\n\nafter",
			want: "before\n\n\ninside\n\n\nafter",
		},
		"nested divs": {
			in:   "{{{#!div style=\"a\"\n{{{#!div style=\"b\"\ninner\n}}}\nouter\n}}}",
			want: "inner\n\nouter", warnings: 2,
		},
		"code inside div": {
			in:   "{{{#!div style=\"a\"\n{{{#!sh\necho }}} '''x'''\n}}}\n}}}",
			want: "```sh\necho }}} '''x'''\n```", warnings: 1,
		},
		"plain code inside div": {
			in:   "{{{#!div\n{{{\n= not heading =\n}}}\n* item\n}}}",
			want: "```\n= not heading =\n```\n* item",
		},
		"unclosed div": {in: "{{{#!div style=\"a\"\nrest of page", want: "rest of page", warnings: 1},
		"div in code":  {in: "{{{\n{{{#!div style=\"a\"\n}}}", want: "```\n{{{#!div style=\"a\"\n```"},
		"windows lines": {
			in: "a\r\n{{{#!div style=\"x\"\r\nb\r\n}}}\r\nc", want: "a\r\n\nb\r\n\nc", warnings: 1,
		},
		"other block with attributes": {
			in:   "{{{#!td style=\"x\"\ncell\n}}}",
			want: "{{{#!td style=\"x\"\ncell\n}}}", warnings: 1,
		},
		"one line block":       {in: "{{{#!div x}}} y", want: "`#!div x` y"},
		"code block unchanged": {in: "{{{#!python\nx = 1\n}}}", want: "```python\nx = 1\n```"},
	})
}
