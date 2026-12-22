package importer

import (
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/internal/utils"
)

// TestEscapedLinksStayText follows links that are escaped with ! in Trac
// through the export conversion and the import, in the order of tickets and
// comments and in that of wiki pages.
func TestEscapedLinksStayText(t *testing.T) {
	dir := t.TempDir()
	changesets := dir + "/changesets.json"
	writeFixture(t, changesets, `{"changesets":{"abcdef123456":"0123456789"}}`)
	refs, err := references.Load(references.Options{
		Enabled: true, Tickets: []int64{1}, ChangesetsFile: changesets,
		WikiPages: []string{"Start", "My Page"}, BaseURL: "https://gl", ProjectPath: "g/p",
	})
	if err != nil {
		t.Fatal(err)
	}
	upload := func(string) (string, bool) { return "/uploads/a.png", true }
	const start = "https://gl/g/p/-/wikis/Start"

	for in, want := range map[string]string{
		// Shown as they are.
		"![[Start]]": "", "![[Start|label]]": "", "![[Start#part|label]]": "", "![[wiki:Start|label]]": "",
		"![[Gone]]": "", "![[ticket:1|label]]": "", "![[ticket:9]]": "", "![[TOC]]": "", "![[BR]]": "",
		"![[TitleIndex]]": "", "![[Image(a.png)]]": "", "![[attachment:a.png|label]]": "",
		"![wiki:Start label]": "", "![wiki:Start]": "", `![wiki:"My Page" label]`: "", "![wiki:Gone label]": "",
		"!wiki:Start": "", `!wiki:"My Page"`: "", "![attachment:a.png label]": "", "!attachment:a.png": "",
		"![ticket:1 label]": "", "![ticket:9 label]": "", "!ticket:1": "", "!comment:1:ticket:1": "",
		"![changeset:abcdef123456]": "", "!changeset:abcdef123456": "", "![abcdef123456]": "",
		"!r12": "", "![12]": "", "!WikiWord": "", "wow![[Start]]": "", "![[Start|'''label''']]": "",
		"![[Start|`code`]]": "",
		// GitLab would link these on its own.
		"!#1":                              `!\#1`,
		"![ticket:1 see #1]":               `![ticket:1 see \#1]`,
		"![http://example.org label]":      `![http\://example.org label]`,
		"![[http://example.org|label]]":    `![[http\://example.org|label]]`,
		"!http://example.org/x?q=ticket:1": `!http\://example.org/x?q=ticket:1`,
		"![mailto:me@example.org label]":   `![mailto:me\@example.org label]`,
		// A parenthesis would make an image of the bracket.
		"![[Start]](old)":          `!\[[Start]](old)`,
		"![wiki:Start label](old)": `!\[wiki:Start label](old)`,
		// Only the escaped link is left out.
		"![[Start]] [[Start]]": "![[Start]] [Start](" + start + ")",
		"! [[Start]]":          "! [Start](" + start + ")",
		"![see] [[Start]]":     "![see] [Start](" + start + ")",
		"http://h/!#1 #1":      "http://h/!#1 #1",
		"[[Image(a.png)]]":     "![a.png](/uploads/a.png)",
		// In a table.
		"||![[Start|label]]||!wiki:Start||!ticket:1||!WikiWord !Two||": `| ![[Start\|label]] | !wiki:Start | !ticket:1 | WikiWord Two |` + "\n| --- | --- | --- | --- |",
		// In code there is nothing to escape.
		"`![[Start]] !#1`": "",
	} {
		if want == "" {
			want = in
		}
		exported, warnings := utils.ConvertTracToMarkdown(in)
		ticket, kept := ticketText(refs, exported, upload)
		wiki, wikiKept := resolveAttachmentRefs(exported, upload)
		wiki = refs.Rewrite(wiki)
		if ticket != want || wiki != want {
			t.Errorf("%q:\n  ticket %q\n    wiki %q\n    want %q", in, ticket, wiki, want)
		}
		if again, _ := resolveAttachmentRefs(refs.RewriteTickets(ticket), upload); again != ticket {
			t.Errorf("%q: a rerun changes %q to %q", in, ticket, again)
		}
		if reported := append(append(append(warnings, kept...), wikiKept...), keptReferences(ticket, true, refs.ListChanged)...); len(reported) != 0 {
			t.Errorf("%q: reported: %s", in, strings.Join(reported, ", "))
		}
	}

	// An escape in a title gets no backslash, which would show there.
	for _, in := range []string{"![ticket:1]", "!ticket:1", "!#1"} {
		if got := refs.RewriteTitle(in); got != in {
			t.Errorf("title %q changed to %q", in, got)
		}
	}
}
