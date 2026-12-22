package utils

import "testing"

func TestTracToMarkdownTables(t *testing.T) {
	in := "||= Stack =|| !WordPress ||\n" +
		"||= Theme           =|| BundesCI von [Twenty](https://x) ||\n" +
		"\n" +
		"||=  Name ||= Firma ||=  Adresse =||\n" +
		"|| Jan || ACME || Wien ||"
	want := "| Stack | WordPress |\n" +
		"| --- | --- |\n" +
		"| **Theme** | BundesCI von [Twenty](https://x) |\n" +
		"\n" +
		"| Name | Firma | Adresse |\n" +
		"| --- | --- | --- |\n" +
		"| Jan | ACME | Wien |"
	if got := TracToMarkdown(in); got != want {
		t.Errorf("tables:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestIndentedTables(t *testing.T) {
	const table = "| c | d |\n| --- | --- |\n| e | f |"
	for name, tc := range map[string]struct{ in, want string }{
		"two spaces":            {"  ||c||d||\n  ||e||f||", table},
		"tabs":                  {"\t||c||d||\n\t||e||f||", table},
		"different indentation": {"    ||c||d||\n ||e||f||", table},
		"header cells":          {"  ||= c =||= d =||\n  ||e||f||", table},
		"links, code and pipe":  {"  ||[wiki:P l]||{{{a|b}}}||x|y||", "| [l](P.md) | `a\\|b` | x\\|y |\n| --- | --- | --- |"},
		"windows line ends":     {"text\r\n  ||c||d||\r\n  ||e||f||\r\n\r\nz", "text\r\n\n" + table + "\n\r\nz"},
		"between paragraphs":    {"text\n  ||c||d||\n  ||e||f||\nz", "text\n\n" + table + "\n\nz"},
		"inside a quote":        {"  q\n  ||c||d||\n  ||e||f||\n  r", "> q\n\n" + table + "\n\n> r"},
		"after a citation":      {"> q\n  ||c||d||\n  ||e||f||", "> q\n\n" + table},
		"in a list item":        {" * l\n   ||c||d||\n   ||e||f||\n * m", "* l\n\n" + table + "\n\n* m"},
		"after a definition":    {" a:: x\n   ||c||d||\n   ||e||f||\n b:: y", "a\n: x\n\n" + table + "\n\nb\n: y"},
		"code block":            {"{{{\n  ||c||d||\n}}}", "```\n  ||c||d||\n```"},
		"citation":              {"> ||c||d||", "> ||c||d||"},
		"quote, no table":       {"  a || b\n    c\n   ", "> a || b\n> c\n>  "},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// Rows that Trac 1.6 accepts besides ||a||b||.
func TestTableRowForms(t *testing.T) {
	const (
		two  = "| a | b |\n| --- | --- |"
		four = two + "\n| c | d |"
	)
	for name, tc := range map[string]struct{ in, want string }{
		"no closing bars":           {"||a||b\n||c||d", four},
		"no closing bars, one cell": {"||a", "| a |\n| --- |"},
		"no closing bars, indented": {"  ||a||b\n  ||c||d", four},
		"no closing bars, windows":  {"||a||b\r\n||c||d\r\n", four + "\n"},
		"no closing bars, header":   {"||= a =||= b\n||c||= d", two + "\n| c | **d** |"},
		"text after a row":          {"||a||b\ntext", two + "\n\ntext"},
		"after a definition":        {" t:: x\n  ||a||b", "t\n: x\n\n" + two},
		"text after the last bars":  {"||a|| b", two},
		"space after the last bars": {"||a||b||  \n||c||d||\t", four},
		"only bars":                 {"||", "|  |\n| --- |"},
		"starts like a condition":   {"|| b && c", "| b && c |\n| --- |"},
		"bars in a line":            {"a || b\nif (a ||\n b || c) {", "a || b\nif (a ||\n b || c) {"},
		"code block":                {"{{{\n|| b\n||a||\\\n||c[[BR]]\n}}}", "```\n|| b\n||a||\\\n||c[[BR]]\n```"},

		"continued":                      {"||a||\\\n||b||\n||c||d||", four},
		"continued, no closing bars":     {"||a||\\\n||b", two},
		"continued, space before":        {"||a|| \\\n||b||", two},
		"continued, indented":            {"  ||a||\\\n  ||b||", two},
		"continued, windows":             {"||a||\\\r\n||b||\r\nx", two + "\n\nx"},
		"continued twice":                {"||a||\\\n||b||\\\n||c||", "| a | b | c |\n| --- | --- | --- |"},
		"continued, empty cell":          {"||a||||\\\n||b||", "| a |  | b |\n| --- | --- | --- |"},
		"continued, header":              {"||=a=||\\\n||=b=||\n||c||d||", four},
		"continued at the end":           {"||a||b||\\", two},
		"continued before a blank line":  {"||a||\\\n\n||b||", "| a |\n| --- |\n\n| b |\n| --- |"},
		"continued before text":          {"||a||b||\\\ntext", two + "\n\ntext"},
		"backslash, then space":          {"||a||\\ \n||c||d||", "| a | \\ |\n| --- | --- |\n| c | d |"},
		"backslash in the last cell":     {"||a||b\\\n||c||d||", "| a | b\\ |\n| --- | --- |\n| c | d |"},
		"line break":                     {"||a[[BR]]b||c||", "| a<br>b | c |\n| --- | --- |"},
		"line break, lower case":         {"||a[[br]]b||c||", "| a<br>b | c |\n| --- | --- |"},
		"line breaks at the edges":       {"||[[BR]]a[[BR]]||[[BR]]b[[BR]][[BR]]", "| <br>a<br> | <br>b<br><br> |\n| --- | --- |"},
		"line break, indented":           {"  ||a[[BR]]b||\r\n", "| a<br>b |\n| --- |\n"},
		"line break after a URL":         {"||http://a.org/x[[BR]]b||", "| http://a.org/x<br>b |\n| --- |"},
		"line break before a !":          {"||a[[BR]]!WikiWord||", "| a<br>WikiWord |\n| --- |"},
		"line break in code":             {"||`[[BR]]`||", "| `[[BR]]` |\n| --- |"},
		"line break outside":             {"||a||b||\nx[[BR]]y || z[[BR]]", two + "\n\nx  \ny || z  \n"},
		"code with bars":                 {"||`c||d`||e||", "| `c\\|\\|d` | e |\n| --- | --- |"},
		"code with bars, braces":         {"||{{{c||d|e}}}||{{{`||`}}}||", "| `c\\|\\|d\\|e` | `` `\\|\\|` `` |\n| --- | --- |"},
		"code with bars, header":         {"||= `c||d` =||e||\n||=`||`=||f", "| `c\\|\\|d` | e |\n| --- | --- |\n| **`\\|\\|`** | f |"},
		"code with bars at the end":      {"||a||`c||`", "| a | `c\\|\\|` |\n| --- | --- |"},
		"code with bars, continued":      {"||`a||\\`||\\\n||`||`||", "| `a\\|\\|\\` | `\\|\\|` |\n| --- | --- |"},
		"code with equals signs and a !": {"||=`=`||`a !b`||", "| `=` | `a !b` |\n| --- | --- |"},
		"code with bars outside":         {"x `||a||` y\n`||a||`", "x `||a||` y\n`||a||`"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestTracToMarkdownLinks(t *testing.T) {
	cases := map[string]string{
		"see [[#Sec|below]]":         "see [below](#Sec)",
		"see [[Page]]":               "see [Page](Page.md)",
		"see [[Page|label]]":         "see [label](Page.md)",
		"keep [[Image(a.png, 400)]]": "keep [[Image(a.png, 400)]]",
		"ref [wiki:Other]":           "ref [Other](Other.md)",
	}
	for in, want := range cases {
		if got := TracToMarkdown(in); got != want {
			t.Errorf("links: TracToMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTracToMarkdownCodeBlocks(t *testing.T) {
	closed := "before\n{{{\ncode line\n}}}\nafter"
	wantClosed := "before\n```\ncode line\n```\nafter"
	if got := TracToMarkdown(closed); got != wantClosed {
		t.Errorf("closed code:\ngot:\n%s\nwant:\n%s", got, wantClosed)
	}

	// rollout-test: block never closed, Trac renders the rest as code.
	unclosed := "text\n{{{#!bash\nsudo su\necho hi"
	wantUnclosed := "text\n```bash\nsudo su\necho hi\n```"
	if got := TracToMarkdown(unclosed); got != wantUnclosed {
		t.Errorf("unclosed code:\ngot:\n%s\nwant:\n%s", got, wantUnclosed)
	}
}
