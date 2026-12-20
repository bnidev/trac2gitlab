package utils

import (
	"strings"
	"testing"
)

func TestOutsideCode(t *testing.T) {
	for in, want := range map[string]string{
		"a":                             "A",
		"a `b` c":                       "A `b` C",
		"a ``b`c`` d":                   "A ``b`c`` D",
		"a\n```go\nb\n```\nc":           "A\n```go\nb\n```\nC",
		"a\n````\n```\nb\n```\n````\nc": "A\n````\n```\nb\n```\n````\nC",
		"a\n```\nb":                     "A\n```\nb",
		"```a``` b":                     "```a``` B",
	} {
		if got := OutsideCode(in, strings.ToUpper); got != want {
			t.Errorf("OutsideCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestTracToMarkdownLeavesCodeAlone covers code that looks like Trac markup.
func TestTracToMarkdownLeavesCodeAlone(t *testing.T) {
	code := "if x:\n    y = '''a'''\n  * no list\n= no heading =\n[wiki:Page label] ^no^ __init__ ,,x,,\nFoo::bar\n----\n||a||b||"
	for name, tc := range map[string]struct{ in, want string }{
		"block":            {"'''b'''\n{{{\n" + code + "\n}}}\n'''a'''", "**b**\n```\n" + code + "\n```\n**a**"},
		"language":         {"{{{\n#!python\n" + code + "\n}}}", "```python\n" + code + "\n```"},
		"unclosed":         {"{{{\n" + code, "```\n" + code + "\n```"},
		"indented block":   {" * item\n   {{{\n   x\n   }}}", "* item\n```\n   x\n```"},
		"text around":      {"see {{{\nx\n}}} end", "see\n```\nx\n```\nend"},
		"windows lines":    {"a\r\n{{{\r\n  x\r\n}}}\r\nb", "a\r\n```\n  x\r\n```\r\nb"},
		"fence in code":    {"{{{\n```\nx\n```\n}}}", "````\n```\nx\n```\n````"},
		"inline braces":    {"use {{{__init__ [wiki:A b]}}} and '''b'''", "use `__init__ [wiki:A b]` and **b**"},
		"inline ends in }": {"{{{f({a})}}} {{{{b}}}}", "`f({a})` `{b}`"},
		"inline backtick":  {"`''a''` {{{a`b}}}", "`''a''` `` a`b ``"},
		"indented quote":   {"  quoted", "> quoted"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
