package importer

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestAttachmentKey(t *testing.T) {
	a := attachmentKey(1, "a.png")
	if a != attachmentKey(1, "a.png") {
		t.Fatal("attachmentKey is not deterministic")
	}
	if a == attachmentKey(2, "a.png") {
		t.Fatal("attachmentKey should include the ticket")
	}
}

func TestAttachmentSection(t *testing.T) {
	ticket := ticketWithAttachments{
		ID: 1,
		Attachments: []trac.Attachment{
			{Filename: "a.png", Author: "jdoe", Time: time.Date(2022, 11, 22, 0, 0, 0, 0, time.UTC)},
			{Filename: "b.pdf"},
		},
	}
	index := map[string]attachmentRecord{
		attachmentKey(1, "a.png"): {TicketID: 1, Filename: "a.png", Markdown: "![a](/uploads/a.png)"},
		attachmentKey(1, "b.pdf"): {TicketID: 1, Filename: "b.pdf", URL: "/uploads/b.pdf"},
	}
	section := attachmentSection(ticket, index, nil)
	for _, want := range []string{"## Attachments", "![a](/uploads/a.png)", "[b.pdf](/uploads/b.pdf)", "uploaded by jdoe on 2022-11-22"} {
		if !strings.Contains(section, want) {
			t.Errorf("section missing %q\n%s", want, section)
		}
	}
}

func TestAttachmentSectionEmpty(t *testing.T) {
	ticket := ticketWithAttachments{ID: 1, Attachments: []trac.Attachment{{Filename: "a.png"}}}
	if got := attachmentSection(ticket, map[string]attachmentRecord{}, nil); got != "" {
		t.Fatalf("expected empty section, got %q", got)
	}
}

func TestLinkAttachmentsListsWhatTheTextDoesNotLink(t *testing.T) {
	ticket := ticketWithAttachments{ID: 1, Attachments: []trac.Attachment{{Filename: "a.png"}, {Filename: "b.png"}, {Filename: "c.png"}, {Filename: "d.png"}}}
	index := map[string]attachmentRecord{}
	for _, a := range ticket.Attachments {
		index[attachmentKey(1, a.Filename)] = attachmentRecord{TicketID: 1, Filename: a.Filename, URL: "/uploads/" + a.Filename}
	}
	in := "attachment:a.png [[Image(b.png, 400)]] `attachment:\"c.png\"`\n\n```\n[[Image(d.png)]]\n```"
	want := "[a.png](/uploads/a.png) ![b.png](/uploads/b.png) `attachment:\"c.png\"`\n\n```\n[[Image(d.png)]]\n```" +
		attachmentsHeading + "- [c.png](/uploads/c.png)\n- [d.png](/uploads/d.png)"
	got := linkAttachments(in, ticket, index)
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if again := linkAttachments(got, ticket, index); again != got {
		t.Errorf("a second time changed it to %q", again)
	}
}

func TestAttachmentSectionSkipsReferenced(t *testing.T) {
	ticket := ticketWithAttachments{ID: 1, Attachments: []trac.Attachment{{Filename: "a.png"}, {Filename: "b.pdf"}}}
	index := map[string]attachmentRecord{
		attachmentKey(1, "a.png"): {TicketID: 1, Filename: "a.png", URL: "/uploads/a.png"},
		attachmentKey(1, "b.pdf"): {TicketID: 1, Filename: "b.pdf", URL: "/uploads/b.pdf"},
	}
	section := attachmentSection(ticket, index, map[string]bool{"a.png": true})
	if strings.Contains(section, "a.png") {
		t.Errorf("inline-referenced a.png should not be listed again: %s", section)
	}
	if !strings.Contains(section, "b.pdf") {
		t.Errorf("unreferenced b.pdf should still be listed: %s", section)
	}
}

func TestAttachmentMappingRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trac-attachments.json")
	in := &attachmentMapping{Attachments: []attachmentRecord{{
		TicketID: 1, Filename: "a.png", URL: "/uploads/a.png", Markdown: "![a](/uploads/a.png)",
	}}}
	if err := saveAttachmentMapping(path, in); err != nil {
		t.Fatalf("save: %v", err)
	}
	out, err := loadAttachmentMapping(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(out.Attachments) != 1 || out.Attachments[0].TicketID != 1 || out.Attachments[0].Markdown == "" {
		t.Fatalf("round trip = %+v", out.Attachments)
	}
}

func TestLoadMissingAttachmentMapping(t *testing.T) {
	out, err := loadAttachmentMapping(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("load missing: %v", err)
	}
	if len(out.Attachments) != 0 {
		t.Fatalf("expected empty mapping, got %+v", out.Attachments)
	}
}

func TestResolveAttachmentRefs(t *testing.T) {
	ticket := ticketWithAttachments{
		ID:          7,
		Attachments: []trac.Attachment{{Filename: "sketch.png"}, {Filename: "shot.jpg"}},
	}
	index := map[string]attachmentRecord{
		attachmentKey(7, "sketch.png"): {TicketID: 7, Filename: "sketch.png", URL: "https://gl/uploads/1"},
		attachmentKey(7, "shot.jpg"):   {TicketID: 7, Filename: "shot.jpg", URL: "https://gl/uploads/2"},
	}
	in := `see attachment:"sketch.png" and [[Image(shot.jpg, 400)]] but not attachment:"nope.txt"`
	want := `see [sketch.png](https://gl/uploads/1) and ![shot.jpg](https://gl/uploads/2) but not attachment:"nope.txt"`
	if got, _ := resolveAttachmentRefs(in, ticketAttachmentURL(ticket.ID, index)); got != want {
		t.Errorf("resolveAttachmentRefs:\n got %q\nwant %q", got, want)
	}
	if got, _ := resolveAttachmentRefs(want, ticketAttachmentURL(ticket.ID, index)); got != want {
		t.Errorf("resolveAttachmentRefs not idempotent: %q", got)
	}
}

func TestResolveAttachmentRefForms(t *testing.T) {
	index := map[string]attachmentRecord{}
	for _, name := range []string{"a.png", "b c.png", "Maß.pdf", "notes.md", "a(1).png", "x[1].png"} {
		index[attachmentKey(1, name)] = attachmentRecord{URL: "/u/" + name}
	}
	const a = "[a.png](/u/a.png)"
	for _, tc := range []struct {
		in, want string // want is empty for text that stays as it is
		kept     string
	}{
		// without quotes: the name ends at a space, without punctuation
		{in: "attachment:a.png", want: a},
		{in: "see attachment:a.png, (attachment:a.png) or attachment:a.png.", want: "see " + a + ", (" + a + ") or " + a + "."},
		{in: "**attachment:a.png** <u>attachment:a.png</u> | attachment:a.png |", want: "**" + a + "** <u>" + a + "</u> | " + a + " |"},
		{in: "attachment:Maß.pdf attachment:a(1).png", want: "[Maß.pdf](/u/Maß.pdf) [a(1).png](/u/a(1).png)"},
		{in: "raw-attachment:a.png", want: a},
		{in: "attachment:b c.png", kept: "attachment:b"},
		{in: "attachment:gone.png.", kept: "attachment:gone.png"},
		{in: "attachment: none, attachments:a.png"},
		// with a label
		{in: `[attachment:"a.png" the file]`, want: "[the file](/u/a.png)"},
		{in: "[attachment:a.png the file]", want: "[the file](/u/a.png)"},
		{in: `[attachment:"b c.png" the **file**]`, want: "[the **file**](/u/b c.png)"},
		{in: `[attachment:"x[1].png" file]`, want: "[file](/u/x[1].png)"},
		{in: `[attachment:a.png] [attachment:"a.png"]`, want: a + " " + a},
		{in: "[attachment:a.png the `code` file]", want: "[the `code` file](/u/a.png)"},
		{in: "[attachment:gone.png the file]", kept: "attachment:gone.png"},
		{in: "[attachment:a.png attachment:a.png]", want: "[attachment:a.png](/u/a.png)"},
		// [[attachment:file|label]] after the export
		{in: "[attachment:a.png](attachment:a.png.md)", want: a},
		{in: `[the file](attachment:"b c.png".md)`, want: "[the file](/u/b c.png)"},
		{in: "[attachment:notes.md](attachment:notes.md.md)", want: "[notes.md](/u/notes.md)"},
		{in: "[the file](attachment:gone.png.md)", kept: "attachment:gone.png"},
		// another object's attachment, and this ticket's own by its full name
		{in: "attachment:a.png:ticket:3", kept: "attachment:a.png:ticket:3"},
		{in: `attachment:"a.png:ticket:3"`, kept: `attachment:"a.png:ticket:3"`},
		{in: `attachment:"a.png":ticket:3.`, kept: `attachment:"a.png":ticket:3`},
		{in: "[attachment:a.png:ticket:3 the file]", kept: "attachment:a.png:ticket:3"},
		{in: "[[Image(ticket:3:a.png)]]", kept: "[[Image(ticket:3:a.png)]]"},
		{in: "[attachment:a.png:ticket:1 the file]", want: "[the file](/u/a.png)"},
		{in: "[[Image(ticket:1:a.png)]]", want: "![ticket:1:a.png](/u/a.png)"},
		// code, escapes, and text that belongs to something else
		{in: "`attachment:\"a.png\"` `[[Image(a.png)]]` ``attachment:a.png``"},
		{in: "```\nattachment:\"a.png\"\n[attachment:a.png x]\n[[Image(a.png)]]\n```"},
		{in: "[[Image(a.png, alt=`x`)]] `y`", want: "![a.png](/u/a.png) `y`"},
		{in: `!attachment:"a.png" !attachment:a.png ![attachment:a.png x] ![[Image(a.png)]]`},
		{in: `https://trac/attachment:a.png [attachment:"a.png"](https://trac/x) [[Include(attachment:"a.png")]]`},
	} {
		want := tc.want
		if want == "" {
			want = tc.in
		}
		got, kept := resolveAttachmentRefs(tc.in, ticketAttachmentURL(1, index))
		if got != want || strings.Join(kept, " ") != tc.kept {
			t.Errorf("%q:\n got %q, kept %q\nwant %q, kept %q", tc.in, got, kept, want, tc.kept)
		}
		if again, _ := resolveAttachmentRefs(got, ticketAttachmentURL(1, index)); again != got {
			t.Errorf("%q: a second time gives %q", got, again)
		}
	}
}
