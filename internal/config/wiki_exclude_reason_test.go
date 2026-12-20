package config

import "testing"

func TestWikiExclusionReason(t *testing.T) {
	opts := ExportOptions{
		WikiExclude:        []string{"Trac*", "SandBox"},
		WikiExcludeAuthors: []string{"trac"},
	}
	cases := []struct {
		name, author, want string
	}{
		{"TracGuide", "alice", "name matches Trac*"},
		{"SandBox", "alice", "name matches SandBox"},
		{"Notes", "trac", "author trac"},
		{"Notes", " TRAC ", "author trac"},
		{"WikiStart", "alice", ""},
		// The name rule is checked first, like WikiExcluded always did.
		{"TracGuide", "trac", "name matches Trac*"},
	}
	for _, tc := range cases {
		if got := opts.WikiExclusionReason(tc.name, tc.author); got != tc.want {
			t.Errorf("WikiExclusionReason(%q, %q) = %q, want %q", tc.name, tc.author, got, tc.want)
		}
		if got, want := opts.WikiExcluded(tc.name, tc.author), tc.want != ""; got != want {
			t.Errorf("WikiExcluded(%q, %q) = %v, want %v", tc.name, tc.author, got, want)
		}
	}
}

func TestWikiAuthorExcluded(t *testing.T) {
	opts := ExportOptions{WikiExcludeAuthors: []string{"trac"}}
	if !opts.WikiAuthorExcluded(" Trac ") {
		t.Error("author match must ignore case and surrounding space")
	}
	if opts.WikiAuthorExcluded("alice") {
		t.Error("alice is not excluded")
	}
	if (ExportOptions{}).WikiAuthorExcluded("trac") {
		t.Error("empty config excludes nobody")
	}
}
