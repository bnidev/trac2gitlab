package utils

import "testing"

func TestCommitTicketReference(t *testing.T) {
	const (
		rev  = "1f0c3a5b7d9e2f4a6b8c0d1e3f5a7b9c1d2e4f60"
		head = `In [changeset:"` + rev + `/my__repo__x" 160:1f0c3a5b7d9e]:`
		args = `#!CommitTicketReference repository="my__repo__x" revision="` + rev + `"`
		// What older versions made of args where the block was not in a fence.
		oldArgs = `#!CommitTicketReference repository="my<u>repo</u>x" revision="` + rev + `"`
	)
	for _, tc := range []struct{ name, message, want, old string }{
		{"plain", "fixed '''it''' [refs #2]", "fixed **it** [refs #2]", "```\n" + args + "\nfixed '''it''' [refs #2]\n```"},
		{"old block", "fixed '''it''' [refs #2]", "fixed **it** [refs #2]", "{{{" + oldArgs + "\nfixed **it** [refs #2]\n}}}"},
		{"code in it", "a\n{{{\nx '''y'''\n}}}\nb", "a\n```\nx '''y'''\n```\nb", "{{{" + oldArgs + "\na\n```\nx '''y'''\n```\nb\n}}}"},
		{"list", " * a\n * b", "* a\n* b", "{{{" + oldArgs + "\n* a\n* b\n}}}"},
		{"braces in a line", "use {{{x}}} or }}}", "use `x` or }}}", "{{{" + oldArgs + "\nuse `x` or }}}\n}}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := head + "\n\n" + tc.want
			for _, open := range []string{"{{{" + args, "{{{\n" + args} {
				got, warnings := ConvertTracToMarkdown(head + "\n" + open + "\n" + tc.message + "\n}}}")
				if got != want || len(warnings) > 0 {
					t.Errorf("got %q, warnings %q\nwant %q", got, warnings, want)
				}
			}
			if got := UnwrapCommitBlock(head + "\n" + tc.old); got != want {
				t.Errorf("older export: got  %q\nwant %q", got, want)
			}
			if got := UnwrapCommitBlock(want); got != want {
				t.Errorf("new export changed to %q", got)
			}
		})
	}
}
