package utils

import (
	"strings"
	"testing"
)

// Bars that part no cells in Trac 1.6.
func TestBarsInTableCells(t *testing.T) {
	const (
		one  = "\n| --- |"
		two  = "\n| --- | --- |"
		code = "<code>x&#92;&#124;y</code>"
	)
	for name, tc := range map[string]struct{ in, want string }{
		// A code span cannot show an odd number of backslashes before a bar.
		"code, backslash":            {"||a||`x\\|y`||", "| a | " + code + " |" + two},
		"code, backslash, braces":    {"||a||{{{x\\|y}}}||", "| a | " + code + " |" + two},
		"code, two backslashes":      {"||`x\\\\|y`||", "| `x\\\\\\|y` |" + one},
		"code, three backslashes":    {"||`x\\\\\\|y`||", "| <code>x&#92;&#92;&#92;&#124;y</code> |" + one},
		"code, backslash at the end": {"||`x\\`||`x|y\\`||", "| `x\\` | `x\\|y\\` |" + two},
		"code, backslash, bars":      {"||`x\\||y\\`||", "| <code>x&#92;&#124;&#124;y&#92;</code> |" + one},
		"code, backslash, backticks": {"||{{{`x\\|y`}}}||", "| <code>&#96;x&#92;&#124;y&#96;</code> |" + one},
		"code, backslash, header":    {"||=`x\\|y`=||b||\n||=`x\\|y`=||", "| " + code + " | b |" + two + "\n| **" + code + "** |  |"},
		"code, backslash, markup":    {"||`*a* <b> #1 \\|`||", "| <code>&#42;a&#42; &#60;b&#62; &#35;1 &#92;&#124;</code> |" + one},
		"code, backslash, no table":  {"`x\\|y`", "`x\\|y`"},
		"text, backslash":            {"||a\\|b||c||", "| a\\\\\\|b | c |" + two},
		"text, two backslashes":      {"||a\\\\|b||", "| a\\\\\\|b |" + one},

		"escaped":                {"||a!||b||", "| a\\|\\|b |" + one},
		"escaped at the start":   {"||!||a||b||", "| \\|\\|a | b |" + two},
		"escaped at the end":     {"||a||b!||", "| a | b\\|\\| |" + two},
		"escaped, continued":     {"||a!||\\\n||b||", "| a\\|\\|\\ |" + one + "\n| b |"},
		"escaped, next line":     {"||a||\\\n||b!||c||", "| a | b\\|\\|c |" + two},
		"escaped twice":          {"||a!!||b||", "| a!\\|\\|b |" + one},
		"escaped, four bars":     {"||a!||||b||", "| a\\|\\|\\|\\|b |" + one},
		"escaped, header":        {"||=a!||b=||c||", "| a\\|\\|b | c |" + two},
		"escaped, equals signs":  {"||a!=||b!||=||c||", "| a=\\|\\|b\\|\\|= | c |" + two},
		"escaped, in code":       {"||`a!||b`||{{{!||}}}||", "| `a!\\|\\|b` | `!\\|\\|` |" + two},
		"escaped after a link":   {"||http://a.org/x!||b||", "| http://a.org/x\\|\\|b |" + one},
		"escaped, no table":      {"a!||b\n!||c||\n```\n||a!||b||\n```", "a!||b\n!||c||\n```\n||a!||b||\n```"},
		"a ! with a space after": {"||a! ||b||", "| a! | b |" + two},

		"wiki link":              {"||a||[wiki:P a||b]||", "| a | [a\\|\\|b](P.md) |" + two},
		"wiki link, quoted":      {"||[wiki:\"A b\" a||b]||", "| [a\\|\\|b](<A b.md>) |" + one},
		"URL link":               {"||[http://h a||b]||c||", "| [a\\|\\|b](http://h) | c |" + two},
		"URL link, escape in it": {"||[http://h a!||b]||", "| [a!\\|\\|b](http://h) |" + one},
		"URL link, header":       {"||=[http://h a||b]=||", "| [a\\|\\|b](http://h) |" + one},
		"wiki link, double":      {"||[[wiki:P|a||b]]||", "| [a\\|\\|b](P.md) |" + one},
		"page link":              {"||[[P|a||b]]||[[P|c]]||", "| [a\\|\\|b](P.md) | [c](P.md) |" + two},
		"page link, only bars":   {"||[[P||b]]||", "| [\\|b](P.md) |" + one},
		"URL link, double":       {"||[[http://h|a||b]]||", "| [a\\|\\|b](http://h) |" + one},
		"ticket link":            {"||[ticket:1 a||b]||[[ticket:1|a||b]]||", "| [ticket:1 a\\|\\|b] | [ticket:1 a\\|\\|b] |" + two},
		"link kept as text":      {"||[source:x a||b]||[/x a||b]||", "| [source:x a\\|\\|b] | [/x a\\|\\|b] |" + two},
		"escaped link":           {"||![[P|a||b]]||![wiki:P a||b]||", "| ![[P\\|a\\|\\|b]] | ![wiki:P a\\|\\|b] |" + two},
		"macro":                  {"||[[Image(a.png, title=x||y)]]||b||", "| [[Image(a.png, title=x\\|\\|y)]] | b |" + two},
		"two links in a cell":    {"||[http://h a||b] [http://h c||d]||", "| [a\\|\\|b](http://h) [c\\|\\|d](http://h) |" + one},
		"text in brackets":       {"||[a||b]||", "| [a | b] |" + two},
		"open bracket":           {"||[a||b||", "| [a | b |" + two},
		"open URL link":          {"||[http://h a||b||", "| [http://h a | b |" + two},
		"open double brackets":   {"||[[P|a||b||", "| [[P\\|a | b |" + two},
		"open, then line break":  {"||[[a||b[[BR]]c||", "| [[a | b<br>c |" + two},
		"open, then escaped":     {"||[a:b ![[P]]||c]||", "| [a:b ![[P]] | c] |" + two},
	} {
		t.Run(name, func(t *testing.T) {
			got, warnings := ConvertTracToMarkdown(tc.in)
			if got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
			if w := strings.Join(warnings, "\n"); strings.Contains(w, "\x01") {
				t.Errorf("marker in warnings %q", w)
			}
		})
	}
}
