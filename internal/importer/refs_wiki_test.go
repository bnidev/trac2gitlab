package importer

import (
	"reflect"
	"sort"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestWikiPageNamesLeavesOutExcludedPages(t *testing.T) {
	pages := map[string]WikiPageFile{
		"TracGuide": {Meta: trac.WikiPage{Name: "TracGuide", Author: "trac"}},
		"TracLinks": {Meta: trac.WikiPage{Name: "TracLinks", Author: "alice"}},
		"WikiStart": {Meta: trac.WikiPage{Name: "WikiStart", Author: "alice"}},
		"notes":     {Meta: trac.WikiPage{Name: "notes", Author: "bob"}},
	}
	cfg := &config.Config{ExportOptions: config.ExportOptions{
		WikiExcludeAuthors: []string{"trac"},
		WikiExclude:        []string{"TracL*"},
	}}
	got := wikiPageNames(cfg, pages)
	sort.Strings(got)
	// Only pages that will exist in GitLab count: a link to an excluded page
	// must stay as it was instead of pointing at a page that is never created.
	if want := []string{"WikiStart", "notes"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("wikiPageNames = %v, want %v", got, want)
	}
}

func TestWikiPageNamesWithoutExclusionsKeepsAll(t *testing.T) {
	pages := map[string]WikiPageFile{"A": {}, "B": {}}
	if got := wikiPageNames(&config.Config{}, pages); len(got) != 2 {
		t.Fatalf("empty config keeps every page, got %v", got)
	}
}
