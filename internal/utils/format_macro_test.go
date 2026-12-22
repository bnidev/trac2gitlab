package utils

import (
	"reflect"
	"testing"
)

func TestConvertWarnsAboutMacros(t *testing.T) {
	const kept = " kept: this Trac macro has no Markdown form"
	for name, tc := range map[string]struct {
		in, want string
		warnings []string
	}{
		"unknown macro":   {in: "[[UnknownMacro(arg)]]", want: "[[UnknownMacro(arg)]]", warnings: []string{"[[UnknownMacro(arg)]]" + kept}},
		"title index":     {in: "a [[TitleIndex(Parent/)]] b", want: "a [[TitleIndex(Parent/)]] b", warnings: []string{"[[TitleIndex(Parent/)]]" + kept}},
		"nested brackets": {in: "[[X(a(b), [c])]]", want: "[[X(a(b), [c])]]", warnings: []string{"[[X(a(b), [c])]]" + kept}},
		"code in args":    {in: "[[X(`a`)]]", want: "[[X(`a`)]]", warnings: []string{"[[X(`a`)]]" + kept}},
		"no arguments": {in: "[[TitleIndex]]", want: "[TitleIndex](TitleIndex.md)", warnings: []string{
			"[[TitleIndex]] changed to a page link: this Trac macro has no Markdown form",
		}},
		"page link": {in: "[[Page]] [[Page|label]]", want: "[Page](Page.md) [label](Page.md)"},
		"url link":  {in: "[[http://example.org|label]] [[mailto:a@b.c]]", want: "[label](http://example.org) [mailto:a@b.c](mailto:a@b.c)"},
		"object links": {
			in:   "[[source:trunk/a(b)|label]] [[query:status=new]] [[comment:2|x]]",
			want: "[source:trunk/a(b) label] [query:status=new] [comment:2 x]",
			warnings: []string{
				"source:trunk/a(b) kept: " + NoLinkForm, "query:status=new kept: " + NoLinkForm, "comment:2 kept: " + NoLinkForm,
			},
		},
		"spaces in link": {
			in: "[[ source:trunk/x | l ]] [[ milestone:1.0 ]]", want: "[source:trunk/x l] [milestone:1.0]",
			warnings: []string{"source:trunk/x kept: " + NoLinkForm, "milestone:1.0 kept: " + NoLinkForm},
		},
		"links for the import": {in: "[[ticket:3|x]] [[attachment:a b.png|x]] [[Ns:Page|x]]", want: `[ticket:3 x] [attachment:"a b.png" x] [x](Ns:Page.md)`},
		"line break":           {in: "a[[BR]]b", want: "a  \nb"},
		"toc":                  {in: "[[TOC]]", want: "[[_TOC_]]"},
		"image":                {in: "[[Image(x.png)]]", want: "[[Image(x.png)]]"}, // resolved by the importer
		"escaped":              {in: "![[X(a)]]", want: "![[X(a)]]"},
		"inline code":          {in: "`[[X(a)]]` {{{[[X(b)]]}}}", want: "`[[X(a)]]` `[[X(b)]]`"},
		"code block":           {in: "{{{\n[[X(a)]]\n}}}", want: "```\n[[X(a)]]\n```"},
		"kept toc once": {in: "[[TOC(Other)]]", want: "[[TOC(Other)]]", warnings: []string{
			"[[TOC(Other)]] kept: GitLab's table of contents cannot list other pages",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			got, warnings := ConvertTracToMarkdown(tc.in)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if !reflect.DeepEqual(warnings, tc.warnings) {
				t.Errorf("warnings = %q, want %q", warnings, tc.warnings)
			}
		})
	}
}
