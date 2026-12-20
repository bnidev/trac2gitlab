package importer

import "testing"

func TestEscapeQuickActions(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"command", "/close", `\/close`},
		{"after text", "done\n/assign @root\nbye", "done\n\\/assign @root\nbye"},
		{"indented", "  /close", `  \/close`},
		{"windows line ends", "a\r\n/close\r\n", "a\r\n\\/close\r\n"},
		{"inside a line", "see a/b and /close", "see a/b and /close"},
		{"comment marker", "// note", "// note"},
		{"fenced code", "```\n/close\n```\n/close", "```\n/close\n```\n\\/close"},
		{"one-line fence", "```x```\n/close", "```x```\n\\/close"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := escapeQuickActions(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
