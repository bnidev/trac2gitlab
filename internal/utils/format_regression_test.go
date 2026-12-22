package utils

import "testing"

// TestTracToMarkdownRegression pins conversions that already work, so a fix for
// one Trac construct does not change another.
func TestTracToMarkdownRegression(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"font styles":       {"'''bold''' and ''italic'' and '''''both'''''", "**bold** and *italic* and ***both***"},
		"under sup sub":     {"__under__ ^sup^ ,,sub,,", "<u>under</u> <sup>sup</sup> <sub>sub</sub>"},
		"line break":        {"line[[BR]]next", "line  \nnext"},
		"rule":              {"----", "---"},
		"external link":     {"[http://example.com Example]", "[Example](http://example.com)"},
		"wiki link":         {"[wiki:Page Label]", "[Label](Page.md)"},
		"flat list":         {"* one\n* two", "* one\n* two"},
		"dash list":         {"- dash item", "* dash item"},
		"ordered list":      {"1. first\n2. second", "1. first\n1. second"},
		"definition":        {" term:: definition", "term\n: definition"},
		"quote":             {"  quoted text", "> quoted text"},
		"heading no closer": {"== Sub", "## Sub"},
		"inline code":       {"inline {{{code}}} and `tick`", "inline `code` and `tick`"},
		"table":             {"||a||b||\n||c||d||", "| a | b |\n| --- | --- |\n| c | d |"},
		"trac links":        {"see [[Page]] and [[#a|b]]", "see [Page](Page.md) and [b](#a)"},
		"image kept":        {"keep [[Image(a.png)]]", "keep [[Image(a.png)]]"},
		"escaped wiki word": {"!WikiWord", "!WikiWord"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// TestTracToMarkdownCodeUnchanged checks that code holding every construct the
// converter rewrites comes out byte for byte.
func TestTracToMarkdownCodeUnchanged(t *testing.T) {
	code := "= Title =\n== Sub ==\n * a\n   * b\n 1. x\n    a. y\n[[TOC]]\n[[PageOutline(2-3)]]\n[[Image(shot.png)]]\n#!div style=\"color: red\""
	for name, tc := range map[string]struct{ in, want string }{
		"plain":    {"{{{\n" + code + "\n}}}", "```\n" + code + "\n```"},
		"language": {"{{{#!sh\n" + code + "\n}}}", "```sh\n" + code + "\n```"},
		"unclosed": {"{{{\n" + code, "```\n" + code + "\n```"},
		"inline":   {"{{{[[TOC]] = a =}}}", "`[[TOC]] = a =`"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
