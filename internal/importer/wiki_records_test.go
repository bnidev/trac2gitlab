package importer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// fakeWiki keeps pages by slug. Like GitLab, it finds a page whatever the case
// of its slug, and refuses a second page with the same one.
type fakeWiki struct {
	pages      map[string]string
	writes     int
	loseAnswer bool // store the next page, then drop the answer
}

func (f *fakeWiki) find(slug string) (string, bool) {
	for s := range f.pages {
		if strings.EqualFold(s, slug) {
			return s, true
		}
	}
	return "", false
}

func (f *fakeWiki) mux() *http.ServeMux {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{"id": 1}) })
	mux.HandleFunc("GET /api/v4/projects/1/wikis", func(w http.ResponseWriter, _ *http.Request) {
		list := []any{}
		for slug, content := range f.pages {
			list = append(list, map[string]any{"slug": slug, "content": content})
		}
		reply(w, list)
	})
	mux.HandleFunc("POST /api/v4/projects/1/wikis", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Title, Content string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		slug := references.Slug(in.Title)
		if _, ok := f.find(slug); ok {
			http.Error(w, `{"message":"Duplicate page"}`, http.StatusBadRequest)
			return
		}
		f.writes++
		f.pages[slug] = in.Content
		if f.loseAnswer {
			f.loseAnswer = false
			http.Error(w, "gone", http.StatusBadRequest)
			return
		}
		reply(w, map[string]any{"slug": slug})
	})
	mux.HandleFunc("PUT /api/v4/projects/1/wikis/{slug}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Content string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		slug, _ := f.find(r.PathValue("slug"))
		f.writes++
		f.pages[slug] = in.Content
		reply(w, map[string]any{"slug": slug})
	})
	return mux
}

// exportWikiPage writes a page by ann whose text is its name.
func exportWikiPage(t *testing.T, cfg *config.Config, name string) {
	t.Helper()
	base := filepath.Join(cfg.ExportOptions.ExportDir, "wiki", name+".v1")
	writeFixture(t, base+".json", fmt.Sprintf(`{"name":%q,"version":1,"author":"ann"}`, name))
	writeFixture(t, base+".md", "text of "+name)
}

// importedText is what an import writes for a page of exportWikiPage.
func importedText(name string) string {
	return wikiContent("text of "+name, trac.WikiPage{Author: "ann", Version: 1})
}

// TestWikiCollisionsWriteNothing covers #162: pages that would share a GitLab
// page are refused in every run, whatever GitLab already holds.
func TestWikiCollisionsWriteNothing(t *testing.T) {
	for _, tc := range []struct {
		name, a, b string
	}{
		{"space and dash", "My Page", "My-Page"},
		{"case", "Start", "start"},
		{"several spaces", "My  Page", "My Page"},
		{"folder", "Dir/My Page", "Dir/My-Page"},
		{"case of the folder", "Dir/Page", "dir/Page"},
		{"umlauts", "Über uns", "über-Uns"},
	} {
		for _, existing := range []string{"", tc.a, tc.b} {
			t.Run(tc.name+"/"+existing, func(t *testing.T) {
				fake := &fakeWiki{pages: map[string]string{}}
				if existing != "" {
					fake.pages[references.Slug(existing)] = importedText(existing)
				}
				client, cfg := targetFixture(t, fake.mux())
				for _, name := range []string{tc.a, tc.b, "Other"} {
					exportWikiPage(t, cfg, name)
				}
				for _, dryRun := range []bool{true, false, false} {
					cfg.DryRun = dryRun
					_, checkErr := CheckTarget(client, cfg, 1, nil)
					_, importErr := ImportWiki(client, cfg)
					for _, err := range []error{checkErr, importErr} {
						if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", tc.a)) || !strings.Contains(err.Error(), fmt.Sprintf("%q", tc.b)) {
							t.Fatalf("error %v does not name both pages", err)
						}
					}
				}
				if fake.writes != 0 {
					t.Fatalf("%d writes", fake.writes)
				}
			})
		}
	}
}

// TestWikiPageKeepsItsSource leaves out the imported page of a colliding pair
// afterwards: the other one must not replace it.
func TestWikiPageKeepsItsSource(t *testing.T) {
	fake := &fakeWiki{pages: map[string]string{}}
	client, cfg := targetFixture(t, fake.mux())
	run := func(exclude string) error {
		cfg.ExportOptions.WikiExclude = []string{exclude}
		_, checkErr := CheckTarget(client, cfg, 1, nil)
		res, err := ImportWiki(client, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if (checkErr != nil) != (res.Failed > 0) {
			t.Fatalf("check says %v, import %+v", checkErr, res)
		}
		return checkErr
	}
	exportWikiPage(t, cfg, "My Page")
	exportWikiPage(t, cfg, "My-Page")
	for range 2 {
		if err := run("My-Page"); err != nil {
			t.Fatal(err)
		}
	}
	// Also when the excluded page is no longer in the export.
	for range 2 {
		if err := run("My Page"); err == nil || !strings.Contains(err.Error(), `was imported from the Trac page "My Page"`) {
			t.Fatalf("err = %v", err)
		}
		if err := os.RemoveAll(filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "My Page.v1.json")); err != nil {
			t.Fatal(err)
		}
	}
	if fake.pages["My-Page"] != importedText("My Page") || fake.writes != 1 {
		t.Fatalf("pages %q after %d writes", fake.pages, fake.writes)
	}

	delete(fake.pages, "My-Page") // as the message says
	for range 2 {
		if err := run("My Page"); err != nil {
			t.Fatal(err)
		}
	}
	if fake.pages["My-Page"] != importedText("My-Page") || fake.writes != 2 {
		t.Fatalf("pages %q after %d writes", fake.pages, fake.writes)
	}
}

// TestWikiPageOfInterruptedRun: the answer for a created page is lost, so the
// run does not know it exists. The next runs still know its source.
func TestWikiPageOfInterruptedRun(t *testing.T) {
	fake := &fakeWiki{pages: map[string]string{}, loseAnswer: true}
	client, cfg := targetFixture(t, fake.mux())
	exportWikiPage(t, cfg, "My Page")
	exportWikiPage(t, cfg, "My-Page")
	for _, tc := range []struct {
		exclude string
		failed  int
	}{{"My-Page", 1}, {"My Page", 1}, {"My-Page", 0}} {
		cfg.ExportOptions.WikiExclude = []string{tc.exclude}
		if res, err := ImportWiki(client, cfg); err != nil || res.Failed != tc.failed {
			t.Fatalf("without %s: %+v, %v", tc.exclude, res, err)
		}
	}
	if fake.pages["My-Page"] != importedText("My Page") || fake.writes != 1 {
		t.Fatalf("pages %q after %d writes", fake.pages, fake.writes)
	}
}

// TestWikiOwnerWithoutRecord is about projects of older versions.
func TestWikiOwnerWithoutRecord(t *testing.T) {
	page := func(author string, version int64) WikiPageFile {
		return WikiPageFile{Meta: trac.WikiPage{Author: author, Version: version}}
	}
	footer := func(author string, version int64) string {
		return wikiContent("text", trac.WikiPage{Author: author, Version: version})
	}
	for _, tc := range []struct {
		name, slug, content string
		pages               map[string]WikiPageFile
		want                string
	}{
		{"only page", "My-Page", footer("ann", 1), map[string]WikiPageFile{"My Page": page("ann", 1)}, "My Page"},
		{"older version of the page", "Start", footer("bob", 1), map[string]WikiPageFile{"Start": page("ann", 2)}, "Start"},
		{"footer of another page", "Start", footer("bob", 1), map[string]WikiPageFile{"Start": page("ann", 1)}, ""},
		{"slug keeps the case", "Start", footer("ann", 1), map[string]WikiPageFile{"Start": page("ann", 1), "start": page("ann", 1)}, "Start"},
		{"other case only", "Start", footer("ann", 1), map[string]WikiPageFile{"start": page("ann", 1)}, ""},
		{"footer tells them apart", "My-Page", footer("bob", 1), map[string]WikiPageFile{"My Page": page("ann", 1), "My-Page": page("bob", 1)}, "My-Page"},
		{"same footer", "My-Page", footer("ann", 1), map[string]WikiPageFile{"My Page": page("ann", 1), "My-Page": page("ann", 1)}, ""},
		{"maybe an older version", "My-Page", footer("bob", 1), map[string]WikiPageFile{"My Page": page("ann", 2), "My-Page": page("bob", 1)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.ExportOptions.ExportDir = t.TempDir()
			owners, err := LoadWikiOwners(cfg, "1")
			if err != nil {
				t.Fatal(err)
			}
			owners.pages = tc.pages
			current := &gitlab.Wiki{Slug: tc.slug, Content: tc.content}
			if got, _ := owners.Owner(current); got != tc.want {
				t.Errorf("owner = %q, want %q", got, tc.want)
			}
			// A record of another GitLab project says nothing about this one.
			other := *owners
			other.target = "2"
			if err := other.set(cfg, tc.slug, "Elsewhere"); err != nil {
				t.Fatal(err)
			}
			if got, _ := owners.Owner(current); got != tc.want {
				t.Errorf("owner = %q after a run on another target, want %q", got, tc.want)
			}
		})
	}
}
