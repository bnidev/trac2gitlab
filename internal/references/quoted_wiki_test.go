package references

import (
	"testing"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

// TestQuotedWikiLinks follows a Trac link through the export conversion and the
// import rewrite.
func TestQuotedWikiLinks(t *testing.T) {
	r, err := Load(Options{
		Enabled:   true,
		WikiPages: []string{"Page Name", "Plain", "Guide/First Steps", "Größe und Maß", "Page (old)"},
		BaseURL:   "https://gl", ProjectPath: "g/p",
	})
	if err != nil {
		t.Fatal(err)
	}
	const base = "https://gl/g/p/-/wikis/"
	for name, tc := range map[string]struct{ in, want string }{
		"label":              {`[wiki:"Page Name" the label]`, "[the label](" + base + "Page-Name)"},
		"no label":           {`[wiki:"Page Name"]`, "[Page Name](" + base + "Page-Name)"},
		"single quotes":      {`[wiki:'Page Name' x]`, "[x](" + base + "Page-Name)"},
		"no space":           {`[wiki:"Plain" x]`, "[x](" + base + "Plain)"},
		"section":            {`[wiki:"Page Name#part" x]`, "[x](" + base + "Page-Name#part)"},
		"section with space": {`[wiki:"Page Name#My (part)" x]`, "[x](" + base + "Page-Name#My%20%28part%29)"},
		"subpage":            {`[wiki:"Guide/First Steps" x]`, "[x](" + base + "Guide/First-Steps)"},
		"non-ASCII":          {`[wiki:"Größe und Maß" x]`, "[x](" + base + "Gr%C3%B6%C3%9Fe-und-Ma%C3%9F)"},
		"parentheses":        {`[wiki:"Page (old)" x]`, "[x](" + base + "Page-%28old%29)"},
		"two on a line":      {`[wiki:"Page Name" x], [wiki:"Plain" y]`, "[x](" + base + "Page-Name), [y](" + base + "Plain)"},
		"bare":               {`see (wiki:"Page Name").`, "see ([Page Name](" + base + "Page-Name))."},
		"bare section":       {`wiki:'Page Name#part'`, "[Page Name#part](" + base + "Page-Name#part)"},
		"missing page":       {`[wiki:"No Page" x]`, "[x](<No Page.md>)"},
		"missing bare":       {`wiki:"No Page"`, `wiki:"No Page"`},
		"code":               {"`[wiki:\"Page Name\" x]`\n{{{\nwiki:\"Page Name\"\n}}}", "`[wiki:\"Page Name\" x]`\n```\nwiki:\"Page Name\"\n```"},
		"unquoted":           {"[wiki:Plain x] wiki:Plain", "[x](" + base + "Plain) [Plain](" + base + "Plain)"},
		"unquoted section":   {"[wiki:Plain#part x]", "[x](" + base + "Plain#part)"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := r.Rewrite(utils.TracToMarkdown(tc.in)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	// An issue title is rewritten without the export conversion.
	if got, want := r.Rewrite(`[wiki:"Page Name" x]`), "[x]("+base+"Page-Name)"; got != want {
		t.Errorf("unconverted: got %q, want %q", got, want)
	}
}
