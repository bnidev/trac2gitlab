package importer

import (
	"testing"

	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/internal/utils"
)

// TestBarsInTableCells follows table cells with bars through the export and the
// import. Code with a backslash before a bar is no Markdown code there, but
// nothing in it is a reference.
func TestBarsInTableCells(t *testing.T) {
	refs, err := references.Load(references.Options{
		Enabled: true, Tickets: []int64{1}, WikiPages: []string{"Start"}, BaseURL: "https://gl", ProjectPath: "g/p",
	})
	if err != nil {
		t.Fatal(err)
	}
	upload := func(string) (string, bool) { return "/uploads/a.png", true }
	const code = "||`\\|#1 ticket:1 ticket:9 wiki:Start wiki:Gone [abcdef1] attachment:a.png [[Image(a.png)]] ![[Start]] http://h @bob`||"
	for in, want := range map[string]string{
		code:                                  utils.TracToMarkdown(code),
		"||[ticket:1 a||b]||":                 `| [a\|\|b](https://gl/g/p/-/issues/1) |` + "\n| --- |",
		"||[wiki:Start a||b]||":               `| [a\|\|b](https://gl/g/p/-/wikis/Start) |` + "\n| --- |",
		"||[[Start|a||b]]||":                  `| [a\|\|b](https://gl/g/p/-/wikis/Start) |` + "\n| --- |",
		"||[attachment:a.png a||b]||":         `| [a\|\|b](/uploads/a.png) |` + "\n| --- |",
		"||[[Image(a.png, title=x||y)]]||c||": "| ![a.png](/uploads/a.png) | c |\n| --- | --- |",
		"||a!||ticket:1||":                    `| a\|\|#1 |` + "\n| --- |",
	} {
		ticket, kept := ticketText(refs, utils.TracToMarkdown(in), upload)
		if ticket != want {
			t.Errorf("%q:\n got %q\nwant %q", in, ticket, want)
		}
		if again, _ := ticketText(refs, ticket, upload); again != ticket {
			t.Errorf("%q: a rerun changes %q to %q", in, ticket, again)
		}
		if reported := append(kept, keptReferences(ticket, true, refs.ListChanged)...); len(reported) != 0 {
			t.Errorf("%q: reported: %q", in, reported)
		}
	}
}
