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
