package references

import (
	"reflect"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

func wikiTestRefs(t *testing.T) *Refs {
	t.Helper()
	r, err := Load(Options{
		Enabled: true, WikiPages: []string{"Start", "My Page", "Page (old)", "Ns:Page"},
		BaseURL: "https://gl", ProjectPath: "g/p",
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestWikiLinkForms follows a Trac link through the export conversion and the
// import rewrite.
func TestWikiLinkForms(t *testing.T) {
	r := wikiTestRefs(t)
	const start, myPage = "https://gl/g/p/-/wikis/Start", "https://gl/g/p/-/wikis/My-Page"
	for in, want := range map[string]string{
		"[wiki:Start label]":              "[label](" + start + ")",
		"[wiki:Start#part my label]":      "[my label](" + start + "#part)",
		"[wiki:Start#part]":               "[Start#part](" + start + "#part)",
		"wiki:Start#part":                 "[Start#part](" + start + "#part)",
		"(see wiki:Start#part).":          "(see [Start#part](" + start + "#part)).",
		"'''wiki:Start#part''', x":        "**[Start#part](" + start + "#part)**, x",
		"[[wiki:Start]]":                  "[Start](" + start + ")",
		"[[wiki:Start|my label]]":         "[my label](" + start + ")",
		"[[wiki:Start#part|label]]":       "[label](" + start + "#part)",
		"[[wiki:Start#part]]":             "[Start#part](" + start + "#part)",
		`[[wiki:"My Page"|label]]`:        "[label](" + myPage + ")",
		`[[wiki:'My Page#a b' | label ]]`: "[label](" + myPage + "#a%20b)",
		`[[wiki:"My Page"]]`:              "[My Page](" + myPage + ")",
		"[[wiki:My Page|label]]":          "[label](" + myPage + ")",
		`[wiki:"My Page#part" label]`:     "[label](" + myPage + "#part)",
		"[[Start|label]]":                 "[label](" + start + ")",
		"[[Start#part|label]]":            "[label](" + start + "#part)",
		"[[Start#part]]":                  "[Start#part](" + start + "#part)",
		"[[My Page|label]]":               "[label](" + myPage + ")",
		"[[wiki:Page (old)|label]]":       "[label](https://gl/g/p/-/wikis/Page-%28old%29)",
		"[wiki:Ns:Page label]":            "[label](https://gl/g/p/-/wikis/Ns:Page)",
		"||[[wiki:Start|label]]||b||":     "| [label](" + start + ") | b |\n| --- | --- |",
		"[[#part|label]]":                 "[label](#part)",
		"[wiki:Gone#part label]":          "[label](<Gone.md#part>)",
		"[[wiki:Gone|label]]":             "[label](Gone.md)",
	} {
		if got := r.Rewrite(utils.TracToMarkdown(in)); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestWikiLinkLookalikesStay(t *testing.T) {
	r := wikiTestRefs(t)
	for _, in := range []string{
		"`[[wiki:Start|label]] wiki:Start#part`",
		"https://h/wiki:Start#part", "[x](https://h/wiki:Start)", "[x](https://h/Start.md)",
		"[x](https://h/Start#part.md)", "[x](https://h/Start.md#part)", "[x](<https://h/Start.md#part>)",
		"[[Include(wiki:Start)]]", "[[Image(wiki:Start:a.png)]]", "!wiki:Start#part", "![[wiki:Start|label]]",
	} {
		if got := r.Rewrite(utils.TracToMarkdown(in)); got != in {
			t.Errorf("%q changed to %q", in, got)
		}
		block := "```\n" + in + "\n```"
		if got := r.Rewrite(utils.TracToMarkdown("{{{\n" + in + "\n}}}")); got != block {
			t.Errorf("code block: %q changed to %q", block, got)
		}
		if got := WikiLinks(utils.TracToMarkdown(in)); in[0] != '`' && got != nil {
			t.Errorf("%q: taken for wiki links: %q", in, got)
		}
	}
}

// Exports made before the fix hold the broken links.
func TestWikiLinksOfOlderExports(t *testing.T) {
	r := wikiTestRefs(t)
	const start, myPage = "https://gl/g/p/-/wikis/Start", "https://gl/g/p/-/wikis/My-Page"
	for in, want := range map[string]string{
		"[label](Start#part.md)":                       "[label](" + start + "#part)",
		"[Start#part](Start#part.md)":                  "[Start#part](" + start + "#part)",
		"[[Start|label](Start|label.md)]":              "[label](" + start + ")",
		"[[label](Start|my.md)]":                       "[my label](" + start + ")",
		"[[Start#a|label](Start#a|label.md)]":          "[label](" + start + "#a)",
		`[[Page"|my label]("My.md)]`:                   "[my label](" + myPage + ")",
		`| [[Start\|label](Start\|label.md)] | b |`:    "| [label](" + start + ") | b |",
		"[[Start](Start.md)]":                          "[[Start](" + start + ")]",
		"[[Gone|label](Gone|label.md)]":                "[[Gone|label](Gone|label.md)]",
		"[[x](https://h/a.md)] [[x](https://h/a|.md)]": "[[x](https://h/a.md)] [[x](https://h/a|.md)]",
	} {
		if got := r.Rewrite(in); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestWikiLinks(t *testing.T) {
	got := WikiLinks("[a](A.md) [b](<B c.md#d>) [c](https://h/c.md) [d](ticket:3.md) [e](#e) [f](/f)")
	if want := []string{"[a](A.md)", "[b](<B c.md#d>)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
