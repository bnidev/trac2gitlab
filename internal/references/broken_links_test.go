package references

import (
	"cmp"
	"reflect"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

const testCommit = "https://gl/g/p/-/commit/fedcba"

func schemeTestRefs(t *testing.T) *Refs {
	t.Helper()
	r := wikiTestRefs(t)
	r.tickets[3] = 3
	r.changesets["abcdef1234567890"] = "fedcba"
	return r
}

// TestSchemeLinks follows a link in double brackets through the export and the
// import.
func TestSchemeLinks(t *testing.T) {
	r := schemeTestRefs(t)
	const issue, page = "https://gl/g/p/-/issues/3", "https://gl/g/p/-/wikis/Ns:Page"
	for _, tc := range []struct{ in, want, kept, reason string }{
		{in: "[[http://example.org|label]]", want: "[label](http://example.org)"},
		{in: "[[http://example.org|my label]]", want: "[my label](http://example.org)"},
		{in: "[[https://example.org/x]]", want: "[https://example.org/x](https://example.org/x)"},
		{in: "[[https://example.org/a.md|x]] [[https://example.org/a.md]]", want: "[x](https://example.org/a.md) [https://example.org/a.md](https://example.org/a.md)"},
		{in: "[[https://example.org/a_(b)|x]]", want: "[x](https://example.org/a_%28b%29)"},
		{in: "||[[http://example.org|x]]||", want: "| [x](http://example.org) |\n| --- |"},
		{in: "[[mailto:a@b.c|mail]]", want: "[mail](mailto:a@b.c)"},
		{in: "[[ticket:3]] [[ticket:3|the bug]]", want: "#3 [the bug](" + issue + ")"},
		{in: "[[comment:2:ticket:3|his answer]]", want: "[his answer](" + issue + ")"},
		{in: "[[ticket:99|label]]", want: "[ticket:99 label]"},
		{in: "[[changeset:abcdef12]] [[changeset:abcdef12|the fix]]", want: "[abcdef12](" + testCommit + ") [the fix](" + testCommit + ")"},
		{in: "[changeset:abcdef12 the fix]", want: "[the fix](" + testCommit + ")"},
		{in: "[[changeset:999999|the fix]]", want: "[changeset:999999 the fix]"},
		{in: "[[source:trunk/x|label]]", want: "[source:trunk/x label]"},
		{in: "[[milestone:1.0]] [[milestone:My Release|m]]", want: `[milestone:1.0] [milestone:"My Release" m]`},
		{in: "[[Ns:Page|label]] [[wiki:Ns:Page|label]]", want: "[label](" + page + ") [label](" + page + ")"},
		{in: "[[Ns:Page#part|label]]", want: "[label](" + page + "#part)"},
		{in: "[[Ns:Gone|label]]", want: "[Ns:Gone label]", kept: "Ns:Gone"},
		{in: "[[trac:wiki:Start|label]]", want: "[trac:wiki:Start label]", kept: "trac:wiki:Start", reason: NoPrefix},
		{in: "[[foo://bar|label]]", want: "[foo://bar label]", kept: "foo://bar"},
		{in: "[[ http://example.org | x ]] [[ http://example.org|my label ]]", want: "[x](http://example.org) [my label](http://example.org)"},
		{in: "[[ https://example.org/x ]] [[ mailto:a@b.c | mail ]]", want: "[https://example.org/x](https://example.org/x) [mail](mailto:a@b.c)"},
		{in: "[[ ticket:3 | l ]] [[ ticket:3 ]] [[ ticket:99 | l ]]", want: "[l](" + issue + ") #3 [ticket:99 l]"},
		{in: "[[ source:trunk/x | l ]] [[ milestone:1.0 ]]", want: "[source:trunk/x l] [milestone:1.0]"},
		{in: "[[ Ns:Page | l ]] [[ wiki:Start | l ]]", want: "[l](" + page + ") [l](https://gl/g/p/-/wikis/Start)"},
		{in: "[[ Ns:Gone | l ]]", want: "[Ns:Gone l]", kept: "Ns:Gone"},
		{in: "`[[http://example.org|label]]`", want: "`[[http://example.org|label]]`"},
	} {
		exported := utils.TracToMarkdown(tc.in)
		if got := r.Rewrite(exported); got != tc.want {
			t.Errorf("%q:\n got %q\nwant %q", tc.in, got, tc.want)
		}
		var want []KeptLink
		if tc.kept != "" {
			want = []KeptLink{{Target: tc.kept, Reason: cmp.Or(tc.reason, NoWikiPage), text: tc.want}}
		}
		if got := r.KeptLinks(exported); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: kept %+v, want %+v", tc.in, got, want)
		}
	}
}

func TestBrokenLinksOfOlderExports(t *testing.T) {
	r := schemeTestRefs(t)
	for _, tc := range []struct{ in, want, kept string }{
		{in: "[https://example.org/x](https://example.org/x.md)", want: "[https://example.org/x](https://example.org/x)"},
		{in: "[label](http://example.org/.md)", want: "[label](http://example.org/)"},
		{in: "[[label](http://example.org|my)]", want: "[my label](http://example.org)"},
		{in: "[mailto:a@b.c](mailto:a@b.c.md)", want: "[mailto:a@b.c](mailto:a@b.c)"},
		{in: "[label](source:trunk/x.md)", want: "[source:trunk/x label]", kept: "source:trunk/x"},
		{in: "[milestone:1.0](milestone:1.0.md)", want: "[milestone:1.0]", kept: "milestone:1.0"},
		{in: "[the `x` file](source:x.md)", want: "[source:x the `x` file]", kept: "source:x"},
		{in: "[label](ticket:99.md)", want: "[ticket:99 label]"},
		{in: "[the fix](changeset:abcdef12.md)", want: "[the fix](" + testCommit + ")"},
		{in: "[f](attachment:b c.png.md)", want: `[attachment:"b c.png" f]`},
		// These can be right as they are.
		{in: "[label](http://example.org.md)", want: "[label](http://example.org.md)"},
		{in: "[label](https://h/a.md) [https://h/a.md](https://h/a.md)", want: "[label](https://h/a.md) [https://h/a.md](https://h/a.md)"},
		{in: "`[label](source:trunk/x.md)`", want: "`[label](source:trunk/x.md)`"},
	} {
		got := r.Rewrite(tc.in)
		if got != tc.want {
			t.Errorf("%q:\n got %q\nwant %q", tc.in, got, tc.want)
		}
		if again := r.Rewrite(got); again != got {
			t.Errorf("%q: a second time gives %q", got, again)
		}
		var targets string
		for _, link := range r.KeptLinks(tc.in) {
			targets += link.Target
		}
		if targets != tc.kept {
			t.Errorf("%q: kept %q, want %q", tc.in, targets, tc.kept)
		}
	}
}
