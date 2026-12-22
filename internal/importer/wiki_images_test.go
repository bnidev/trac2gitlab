package importer

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestResolveWikiAttachmentRefs(t *testing.T) {
	index := make(map[string]wikiAttachmentRecord)
	for _, record := range []wikiAttachmentRecord{
		{Page: "Page", Filename: "shot.png", URL: "uploads/1/shot.png"},
		{Page: "Page", Filename: "doc.pdf", URL: "uploads/2/doc.pdf"},
		{Page: "Other", Filename: "x.png", URL: "uploads/3/x.png"},
		// Trac's XML-RPC puts the page in front of the file name.
		{Page: "Übersicht/Netz", Filename: "Übersicht/Netz/plan.png", URL: "uploads/4/plan.png"},
		{Page: "Übersicht", Filename: "Übersicht/Straße.png", URL: "uploads/5/Straße.png"},
		{Page: "Übersicht", Filename: "Übersicht/Maß.pdf", URL: "uploads/6/Maß.pdf"},
	} {
		index[wikiAttachmentKey(record.Page, record.Filename)] = record
	}
	for name, tc := range map[string]struct {
		page     string // default "Page"
		in, want string
		kept     []string
	}{
		"image":            {in: "[[Image(shot.png)]]", want: "![shot.png](uploads/1/shot.png)"},
		"image with width": {in: "a [[Image(shot.png, 400px)]] b", want: "a ![shot.png](uploads/1/shot.png) b"},
		"attachment link":  {in: `see attachment:"doc.pdf"`, want: "see [doc.pdf](uploads/2/doc.pdf)"},
		"not uploaded": {
			in: "[[Image(missing.png)]]", want: "[[Image(missing.png)]]", kept: []string{"[[Image(missing.png)]]"},
		},
		"other page attachment": {
			in: "[[Image(x.png)]]", want: "[[Image(x.png)]]", kept: []string{"[[Image(x.png)]]"},
		},
		"subpage": {
			page: "Übersicht/Netz", in: "[[Image(plan.png)]]", want: "![plan.png](uploads/4/plan.png)",
		},
		"non-ASCII name": {
			page: "Übersicht", in: `[[Image(Straße.png)]] attachment:"Maß.pdf"`,
			want: "![Straße.png](uploads/5/Straße.png) [Maß.pdf](uploads/6/Maß.pdf)",
		},
		"attachment of a subpage": {
			page: "Übersicht", in: "[[Image(plan.png)]]", want: "[[Image(plan.png)]]", kept: []string{"[[Image(plan.png)]]"},
		},
		"already linked": {in: "![shot.png](uploads/1/shot.png)", want: "![shot.png](uploads/1/shot.png)"},
		"no macro":       {in: "plain text", want: "plain text"},
	} {
		t.Run(name, func(t *testing.T) {
			page := tc.page
			if page == "" {
				page = "Page"
			}
			got, kept := resolveWikiAttachmentRefs(tc.in, page, index)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if strings.Join(kept, "|") != strings.Join(tc.kept, "|") {
				t.Errorf("kept = %q, want %q", kept, tc.kept)
			}
		})
	}
}

// TestImportWikiResolvesImages imports a page with an inline image: the image
// points at the uploaded attachment, and the attachments section lists only
// the attachments the text does not show already. A rerun, also with a mapping
// that has the other form of the file names, uploads nothing again.
func TestImportWikiResolvesImages(t *testing.T) {
	for name, tc := range map[string]struct{ page, prefix, rerunPrefix string }{
		"bare names":            {page: "Page"},
		"names with the page":   {page: "Page", prefix: "Page/", rerunPrefix: "Page/"},
		"subpage, non-ASCII":    {page: "Übersicht/Netz", prefix: "Übersicht/Netz/", rerunPrefix: "Übersicht/Netz/"},
		"rerun with bare names": {page: "Page", prefix: "Page/"},
	} {
		t.Run(name, func(t *testing.T) { testImportWikiImages(t, tc.page, tc.prefix, tc.rerunPrefix) })
	}
}

func testImportWikiImages(t *testing.T, page, prefix, rerunPrefix string) {
	var created []map[string]any
	uploads := 0
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/v4/projects/1", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": 1, "created_at": "2024-01-01T00:00:00Z"})
	})
	mux.HandleFunc("GET /api/v4/projects/1/wikis", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{}) })
	mux.HandleFunc("POST /api/v4/projects/1/wikis/attachments", func(w http.ResponseWriter, r *http.Request) {
		uploads++
		_, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		url := "uploads/" + string(rune('0'+uploads)) + "/" + header.Filename
		reply(w, map[string]any{"file_name": header.Filename, "link": map[string]any{
			"url": url, "markdown": "[" + header.Filename + "](" + url + ")",
		}})
	})
	mux.HandleFunc("POST /api/v4/projects/1/wikis", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		created = append(created, in)
		reply(w, map[string]any{"slug": in["title"], "title": in["title"], "content": in["content"]})
	})
	client, cfg := targetFixture(t, mux)

	dir := cfg.ExportOptions.ExportDir
	writeMeta := func(prefix string) {
		t.Helper()
		meta, _ := json.Marshal(trac.WikiPage{Name: page, Version: 1, Attachments: []trac.Attachment{
			{Filename: prefix + "shot.png"}, {Filename: prefix + "doc.pdf"},
		}})
		writeFixture(t, filepath.Join(dir, "wiki", page+".v1.json"), string(meta))
	}
	writeMeta(prefix)
	writeFixture(t, filepath.Join(dir, "wiki", page+".v1.md"), "# Page\n[[Image(shot.png)]]\n[[Image(gone.png)]]\n")
	writeFixture(t, filepath.Join(dir, "wiki", "attachments", page, "shot.png"), "png")
	writeFixture(t, filepath.Join(dir, "wiki", "attachments", page, "doc.pdf"), "pdf")

	result, err := ImportWiki(client, cfg)
	if err != nil || result.Failed != 0 {
		t.Fatalf("ImportWiki = %+v, %v", result, err)
	}
	if len(created) != 1 {
		t.Fatalf("created %d pages, want 1", len(created))
	}
	content, _ := created[0]["content"].(string)
	for _, want := range []string{"![shot.png](uploads/1/shot.png)", "[[Image(gone.png)]]", "## Attachments", "[doc.pdf](uploads/2/doc.pdf)"} {
		if !strings.Contains(content, want) {
			t.Errorf("content missing %q:\n%s", want, content)
		}
	}
	if strings.Count(content, "uploads/1/shot.png") != 1 {
		t.Errorf("shot.png must be shown once, inline, not listed again:\n%s", content)
	}

	writeMeta(rerunPrefix)
	if result, err := ImportWiki(client, cfg); err != nil || result.Failed != 0 {
		t.Fatalf("rerun = %+v, %v", result, err)
	}
	if uploads != 2 {
		t.Errorf("uploads after a rerun = %d, want 2", uploads)
	}
}
