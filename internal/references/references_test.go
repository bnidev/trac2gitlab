package references

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRefs() *Refs {
	return &Refs{
		enabled:        true,
		tickets:        map[int64]int64{1: 3, 3: 5},
		changesets:     map[string]string{"abc123456789": "def456789abc"},
		wiki:           map[string]string{"local-dev-setup": "local-dev-setup", "my page": "my-page"},
		baseURL:        "https://gitlab.example.com",
		projectPath:    "group/project",
		unresolvedRefs: map[string]struct{}{},
	}
}

func TestTicketRewrite(t *testing.T) {
	r := testRefs()
	got := r.Rewrite("#1 #3 ticket:1 [ticket:3] ## 1 #99")
	want := "#3 #5 #3 #5 ## 1 #99"
	if got != want {
		t.Fatalf("Rewrite = %q, want %q", got, want)
	}
}

// In Trac, a reference with a prefix is a link to another Trac, never to this one.
func TestPrefixedReferencesStay(t *testing.T) {
	r := testRefs()
	r.wiki["area:wiki:page"] = "area"
	for _, in := range []string{
		"trac:ticket:1", "[trac:ticket:1 x]", "trac:comment:2:ticket:1", "trac:ticket:1#comment:2",
		"trac:wiki:local-dev-setup", "[trac:wiki:local-dev-setup x]", `trac:wiki:"My Page"`, "genshi:wiki:local-dev-setup.",
		"trac:changeset:abc1234", "[trac:changeset:abc1234 x]", "!trac:wiki:local-dev-setup", "see:changeset:abc1234",
	} {
		if got := r.Rewrite(in); got != in {
			t.Errorf("Rewrite(%q) = %q, want it unchanged", in, got)
		}
	}
	const wikis = "https://gitlab.example.com/group/project/-/wikis/"
	for in, want := range map[string]string{
		"see: wiki:local-dev-setup": "see: [local-dev-setup](" + wikis + "local-dev-setup)",
		"wiki:Area:wiki:Page":       "[Area:wiki:Page](" + wikis + "area)",
		"[a](Area:wiki:Page.md)":    "[a](" + wikis + "area)",
		"trac:ticket:1,ticket:1":    "trac:ticket:1,#3",
	} {
		if got := r.Rewrite(in); got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

// The wizard writes no ticket mapping: exported tickets keep their number.
func TestTicketReferences(t *testing.T) {
	r, err := Load(Options{Enabled: true, Tickets: []int64{2, 3}, BaseURL: "https://gl", ProjectPath: "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	const issue2, issue3 = "https://gl/g/p/-/issues/2", "https://gl/g/p/-/issues/3"
	for in, want := range map[string]string{
		"see ticket:3, (ticket:2) and ticket:3.": "see #3, (#2) and #3.",
		"ticket:2 ticket:3: #3":                  "#2 #3: #3",
		"[ticket:3] [ticket:3 the bug]":          "#3 [the bug](" + issue3 + ")",
		"comment:2:ticket:2":                     "[comment 2 of #2](" + issue2 + ")",
		"[comment:2:ticket:2]":                   "[comment 2 of #2](" + issue2 + ")",
		"[comment:2:ticket:2 his answer]":        "[his answer](" + issue2 + ")",
		// [[ticket:3]], [[ticket:3|the bug]] and [[comment:1:ticket:3]] after the export.
		"[ticket:3](ticket:3.md)":                     "#3",
		"[the bug](ticket:3.md)":                      "[the bug](" + issue3 + ")",
		"[comment:1:ticket:3](comment:1:ticket:3.md)": "[comment 1 of #3](" + issue3 + ")",
		"[gone](ticket:9.md)":                         "[ticket:9 gone]",
		"[see ticket:3](https://trac/x)":              "[see #3](https://trac/x)",
		// The label of a link cannot hold another link.
		"[see ticket:3#comment:2](https://trac/x)": "[see comment 2 of #3](https://trac/x)",
		"[see comment:2:ticket:3](https://trac/x)": "[see comment 2 of #3](https://trac/x)",
	} {
		if got := r.Rewrite(in); got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{
		"ticket:9", "[ticket:9 gone]", "comment:2:ticket:9", "comment:2",
		"`ticket:3`", "```\nticket:3 comment:2:ticket:2\n```",
		"https://trac/search?q=ticket:3", "[x](https://trac/ticket:3)", "<https://trac/a:ticket:3>",
		"[[Image(ticket:3:shot.png)]]", "ticket:3:shot.png", "attachment:shot.png:ticket:3", `attachment:"a b.png:ticket:3"`,
		"comment:description:ticket:3", "ticket:2-3", "ticket:2,3", "!ticket:3", "ticket:3a",
	} {
		if got := r.Rewrite(in); got != in {
			t.Errorf("Rewrite(%q) = %q, want it unchanged", in, got)
		}
	}
}

// ticket:N#comment:M is the same as comment:M:ticket:N. Other suffixes link to
// the issue too.
func TestTicketSuffixes(t *testing.T) {
	r, err := Load(Options{Enabled: true, Tickets: []int64{1, 2}, BaseURL: "https://gl", ProjectPath: "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	const target = "(https://gl/g/p/-/issues/1)"
	const comment = "[comment 2 of #1]" + target
	for in, want := range map[string]string{
		"ticket:1#comment:2":                        comment,
		"ticket:#1#comment:2":                       comment,
		"#1#comment:2":                              comment,
		"[ticket:1#comment:2]":                      comment,
		"[ticket:1#comment:2 x]":                    "[x]" + target,
		"[x](ticket:1#comment:2.md)":                "[x]" + target, // older export
		"[#1#comment:2 x]":                          "[x]" + target, // older import
		"(ticket:1#comment:2), ticket:1#comment:2.": "(" + comment + "), " + comment + ".",
		"**ticket:1#comment:2** ticket:1#comment:2: #1#comment:2? #2": "**" + comment + "** " + comment + ": " + comment + "? #2",
		"ticket:1#comment:2,ticket:2":                                 comment + ",#2",
		"| ticket:1#comment:2 | #1#comment:2|":                        "| " + comment + " | " + comment + "|",
		"ticket:1#comment:2 `ticket:1#comment:2`":                     comment + " `ticket:1#comment:2`",
		"ticket:1#anchor.":                                            "[#1#anchor]" + target + ".",
		"ticket:1#größe":                                              "[#1#größe]" + target,
		"ticket:1?x=1&y=2":                                            "[#1?x=1&y=2]" + target,
		"[ticket:1?x=1 x]":                                            "[x]" + target,
		"[ticket:1?x=(1),2 x]":                                        "[x]" + target,
		"[#1?x=1 x]":                                                  "[x]" + target, // older import
		"[ticket:1#comment:description x]":                            "[x]" + target,
		"ticket:1#comment:description":                                "[#1#comment:description]" + target,
		"ticket:1, and ticket:1,ticket:2":                             "#1, and #1,#2",
		"ticket:1-based, ticket:1 - 2":                                "#1-based, #1 - 2",
		"ticket:1-2,ticket:1":                                         "ticket:1-2,#1",
		"is it ticket:1? or #1?":                                      "is it #1? or #1?",
	} {
		got := r.Rewrite(in)
		if got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
		if again := r.RewriteTickets(got); again != got {
			t.Errorf("RewriteTickets(%q) = %q, want it unchanged", got, again)
		}
	}
	for _, in := range []string{
		"ticket:9#comment:2", "[ticket:9#comment:2 x]", "#9#comment:2", "[#9#comment:2 x]", "ticket:9?x=1", "[ticket:9#a x]",
		"!ticket:1#comment:2", "!ticket:#1#comment:2", "![ticket:1#comment:2 x]", `!\#1#comment:2`,
		"ticket:1-3", "ticket:1,2", "ticket:1-2,2", "ticket:1-300", "ticket:1-2?x=1", "[ticket:1,2 x]", "[ticket:1-2]",
		"comment:1:ticket:1-2", "ticket:1:a.png", "[ticket:1:a.png x]", "ticket:1b", "#1-2", "#1,2", "!ticket:1-2",
		"`[ticket:1#comment:2 x]`", "https://trac/ticket:1#comment:2", "[#1 x]",
	} {
		if got := r.Rewrite(in); got != in {
			t.Errorf("Rewrite(%q) = %q, want it unchanged", in, got)
		}
	}
}

// Like ticket:1-3, #1-3 and #1,3 name several tickets. Ticket 1 is issue 9.
func TestShortTicketLists(t *testing.T) {
	r, err := Load(Options{Enabled: true, Tickets: []int64{2, 3}, BaseURL: "https://gl", ProjectPath: "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	r.tickets[1] = 9
	for in, want := range map[string]string{
		"#1-3":                     `\#1-3`,
		"#1,3":                     `\#1,3`,
		"#1-3,5":                   `\#1-3,5`,
		"(#1-3) #1,3, #1-3.":       `(\#1-3) \#1,3, \#1-3.`,
		"#1-3a":                    `\#1-3a`,
		"PR #1-2020":               `PR \#1-2020`,
		"ticket:#1-3":              `ticket:\#1-3`,
		"[#1-3 x](https://h/)":     `[\#1-3 x](https://h/)`,
		"!#1-3":                    `!\#1-3`,
		"#2-3 #3,1":                "#2-3 #3,1", // GitLab links the right issue
		"`#1-3` [[M(#1-3)]] &#1-3": "`#1-3` [[M(#1-3)]] &#1-3",
		"#1,#3 #1, #3 #1, 3":       "#9,#3 #9, #3 #9, 3",
		"#1-based #1 - 3 #1- #1–3": "#9-based #9 - 3 #9- #9–3",
	} {
		got := r.Rewrite(in)
		if got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
		if again := r.RewriteTickets(got); again != got {
			t.Errorf("RewriteTickets(%q) = %q, want it unchanged", got, again)
		}
	}
	// A backslash would show in a title.
	if got, want := r.RewriteTitle("#1-3 #1,3 ticket:#1-3 #1"), "#1-3 #1,3 ticket:#1-3 #9"; got != want {
		t.Errorf("RewriteTitle = %q, want %q", got, want)
	}
}

func TestRewriteTitle(t *testing.T) {
	r := testRefs()
	for in, want := range map[string]string{
		"ticket:3 and comment:2:ticket:1":  "#5 and comment:2:ticket:1",
		"see ticket:3 in wiki:my":          "see #5 in wiki:my",
		"see ticket:3#comment:2, ticket:3": "see ticket:3#comment:2, #5",
		"[ticket:3#comment:2 x]":           "[ticket:3#comment:2 x]",
		"ticket:3?x=1":                     "ticket:3?x=1",
		"#3#comment:2":                     "#3#comment:2",
		"fix wiki:local-dev-setup#part":    "fix wiki:local-dev-setup#part",
		"fix wiki:local-dev-setup":         "fix wiki:local-dev-setup",
		`[wiki:"My Page" x]`:               `[wiki:"My Page" x]`,
		"broken by changeset:abc1234":      "broken by changeset:abc1234",
		"broken by [abc1234]":              "broken by [abc1234]",
	} {
		if got := r.RewriteTitle(in); got != want {
			t.Errorf("RewriteTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewriteLeavesAttachmentsOfAPage(t *testing.T) {
	r, err := Load(Options{Enabled: true, WikiPages: []string{"Page"}})
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"attachment:a.png:wiki:Page":        "attachment:a.png:wiki:Page",
		`attachment:"a b.png:wiki:Page"`:    `attachment:"a b.png:wiki:Page"`,
		`attachment:"a b.png":wiki:Page`:    `attachment:"a b.png":wiki:Page`,
		"attachment:a.png and wiki:Page":    "attachment:a.png and [Page](Page)",
		`attachment:"a b.png" on wiki:Page`: `attachment:"a b.png" on [Page](Page)`,
	} {
		if got := r.Rewrite(in); got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTicketMappingFileWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tickets.json")
	if err := os.WriteFile(path, []byte(`{"tickets":{"1":3,"3":5}}`), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := Load(Options{Enabled: true, Tickets: []int64{1, 2, 3}, TicketsFile: path})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Rewrite("ticket:1 ticket:2 #3 comment:4:ticket:1 [ticket:3 x]"), "#3 #2 #5 comment 4 of #3 x (#5)"; got != want {
		t.Errorf("Rewrite = %q, want %q", got, want)
	}
}

func TestChangesetRewrite(t *testing.T) {
	r := testRefs()
	got := r.Rewrite("changeset:abc1234 and [abc1234] and [deadbeef]")
	if !strings.Contains(got, "[abc1234](https://gitlab.example.com/group/project/-/commit/def456789abc)") {
		t.Fatalf("changeset link missing: %q", got)
	}
	if strings.Count(got, "def456789abc") != 2 {
		t.Fatalf("expected two rewritten changesets: %q", got)
	}
	if !strings.Contains(got, "[deadbeef]") {
		t.Fatalf("unknown bracket hash should stay: %q", got)
	}
}

func TestUnresolvedChangesets(t *testing.T) {
	r := testRefs()
	r.Rewrite("ok changeset:abc1234, unknown changeset:9999999 and [changeset:8888aaaa]")
	if got := r.UnresolvedChangesets(); got != 2 {
		t.Fatalf("UnresolvedChangesets = %d, want 2", got)
	}
}

func TestWikiRewrite(t *testing.T) {
	r := testRefs()
	base := "https://gitlab.example.com/group/project/-/wikis/"
	cases := map[string]string{
		"[wiki:local-dev-setup Setup]": "[Setup](" + base + "local-dev-setup)",
		"[wiki:my page]":               "[my page](" + base + "my-page)",
		"wiki:local-dev-setup":         "[local-dev-setup](" + base + "local-dev-setup)",
		"[Guide](local-dev-setup.md)":  "[Guide](" + base + "local-dev-setup)",
	}
	for in, want := range cases {
		if got := r.Rewrite(in); got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
	}
	if got := r.Rewrite("wiki:missing"); got != "wiki:missing" {
		t.Errorf("unknown wiki = %q", got)
	}
}

func TestSlug(t *testing.T) {
	// Slugs as GitLab 19.5 returned them for these titles.
	for in, want := range map[string]string{
		"Größe und Maß": "Größe-und-Maß", "a_b/Sub Page": "a_b/Sub-Page", "Foo  Bar": "Foo-Bar", "C++ (neu)": "C++-(neu)",
		// Not seen there: from WikiPage#deep_title_squish in GitLab's source.
		"Parent / My Page": "Parent/My-Page",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWikiLinkToUmlautPage(t *testing.T) {
	r, err := Load(Options{Enabled: true, WikiPages: []string{"Übersicht", "C++ (neu)"}, BaseURL: "https://gl", ProjectPath: "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"[wiki:Übersicht Start]": "[Start](https://gl/g/p/-/wikis/%C3%9Cbersicht)",
		"[wiki:C++ (neu)]":       "[C++ (neu)](https://gl/g/p/-/wikis/C++-%28neu%29)",
	} {
		if got := r.Rewrite(in); got != want {
			t.Errorf("Rewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFencedCodeUntouched(t *testing.T) {
	r := testRefs()
	text := "before #1\n```\n#1\n```\nafter #1"
	got := r.Rewrite(text)
	if !strings.Contains(got, "```\n#1\n```") {
		t.Fatalf("code block was rewritten: %q", got)
	}
	if !strings.Contains(got, "before #3") || !strings.Contains(got, "after #3") {
		t.Fatalf("prose not rewritten: %q", got)
	}
}

func TestDisabled(t *testing.T) {
	r := &Refs{enabled: false, tickets: map[int64]int64{1: 3}}
	if got := r.Rewrite("#1"); got != "#1" {
		t.Fatalf("disabled rewrite = %q", got)
	}
}

func TestLoadMissingFiles(t *testing.T) {
	r, err := Load(Options{
		Enabled:        true,
		TicketsFile:    filepath.Join(t.TempDir(), "missing-tickets.json"),
		ChangesetsFile: filepath.Join(t.TempDir(), "missing-changesets.json"),
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := r.Rewrite("#1"); got != "#1" {
		t.Fatalf("missing mapping should not rewrite: %q", got)
	}
	if got := r.Rewrite("see changeset:abcdef123456"); got != "see changeset:abcdef123456" {
		t.Fatalf("missing changeset mapping should not rewrite: %q", got)
	}
	if r.UnresolvedChangesets() != 1 {
		t.Fatalf("expected the unresolved changeset to be reported, got %d", r.UnresolvedChangesets())
	}
}
