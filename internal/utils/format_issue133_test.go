package utils

import "testing"

func TestConvertQuotedWikiLinks(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"label":          {`[wiki:"Page Name" the label]`, `[the label](<Page Name.md>)`},
		"no label":       {`[wiki:"Page Name"]`, `[Page Name](<Page Name.md>)`},
		"single quotes":  {`[wiki:'Page Name' label]`, `[label](<Page Name.md>)`},
		"no space":       {`[wiki:"Page" label]`, `[label](<Page.md>)`},
		"section":        {`[wiki:"Page Name#My Part" label]`, `[label](<Page Name.md#My Part>)`},
		"section only":   {`[wiki:"#part" label]`, `[label](<#part>)`},
		"subpage":        {`[wiki:"Guide/First Steps" go]`, `[go](<Guide/First Steps.md>)`},
		"non-ASCII":      {`[wiki:"Größe und Maß"]`, `[Größe und Maß](<Größe und Maß.md>)`},
		"parentheses":    {`[wiki:"Page (old)" x]`, `[x](<Page (old).md>)`},
		"two on a line":  {`[wiki:"A b" x] and [wiki:"C d" y]`, `[x](<A b.md>) and [y](<C d.md>)`},
		"table cell":     {`||[wiki:"A b" x]||c||`, "| [x](<A b.md>) | c |\n| --- | --- |"},
		"list item":      {` * [wiki:"A b" x]`, `* [x](<A b.md>)`},
		"inline code":    {"`[wiki:\"A b\" x]` {{{[wiki:\"A b\" x]}}}", "`[wiki:\"A b\" x]` `[wiki:\"A b\" x]`"},
		"code block":     {"{{{\n[wiki:\"A b\" x]\n}}}", "```\n[wiki:\"A b\" x]\n```"},
		"unquoted label": {`[wiki:Page "the label"]`, `["the label"](Page.md)`},
		"unquoted":       {`[wiki:Guide/Page#part label]`, `[label](<Guide/Page.md#part>)`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
