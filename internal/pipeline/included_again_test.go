package pipeline

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/state"
)

// fakeTrac serves wiki pages, name to latest author. The info of a page whose
// author is "broken" cannot be read.
func fakeTrac(t *testing.T, pages map[string]string) *config.Config {
	t.Helper()
	method := regexp.MustCompile(`<methodName>([^<]+)</methodName>`)
	param := regexp.MustCompile(`<string>([^<]*)</string>`)
	list := func(values ...string) string {
		return "<array><data><value>" + strings.Join(values, "</value><value>") + "</value></data></array>"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		value := "<array><data></data></array>"
		switch string(method.FindSubmatch(body)[1]) {
		case "system.listMethods":
			value = list("<string>ticket.get</string>", "<string>ticket.query</string>", "<string>wiki.getPage</string>")
		case "system.getAPIVersion":
			value = list("<int>1</int>", "<int>1</int>", "<int>9</int>")
		case "wiki.getAllPages":
			var names []string
			for name := range pages {
				names = append(names, "<string>"+name+"</string>")
			}
			value = list(names...)
		case "wiki.getPageInfo", "wiki.getPageInfoVersion":
			name := string(param.FindSubmatch(body)[1])
			if pages[name] == "broken" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			value = fmt.Sprintf(`<struct><member><name>name</name><value><string>%s</string></value></member><member><name>version</name><value><int>1</int></value></member><member><name>author</name><value><string>%s</string></value></member></struct>`, name, pages[name])
		case "wiki.getPage", "wiki.getPageVersion":
			value = "<string>= Title = #anchor</string>"
		}
		w.Header().Set("Content-Type", "text/xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><methodResponse><params><param><value>%s</value></param></params></methodResponse>`, value)
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{ProjectDir: t.TempDir()}
	cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
	cfg.ExportOptions.ExportDir = filepath.Join(cfg.ProjectDir, "data")
	cfg.ExportOptions.IncludeWiki = true
	return cfg
}

func TestExportNamesPagesIncludedAgain(t *testing.T) {
	type rules struct{ names, authors []string }
	tests := []struct {
		name         string
		firstFull    bool // an export without rules comes first
		atExport     rules
		now          rules
		beforeExport func(pages map[string]string)
		want         string // the pages named, "" for no message
		failed       bool   // the export with the rules is incomplete
	}{
		{name: "by name", firstFull: true, atExport: rules{names: []string{"Tr*"}}, want: "(2): Trac, TracB."},
		{name: "by author", firstFull: true, atExport: rules{authors: []string{"trac"}}, want: "(1): Trac."},
		{name: "never exported", atExport: rules{names: []string{"Trac"}}, want: "(1): Trac."},
		{name: "still excluded", firstFull: true, atExport: rules{names: []string{"Trac"}}, now: rules{names: []string{"Trac"}}},
		{name: "now excluded by the other rule", firstFull: true, atExport: rules{names: []string{"Trac"}}, now: rules{authors: []string{"trac"}}},
		{name: "one of two", firstFull: true, atExport: rules{names: []string{"Tr*"}}, now: rules{names: []string{"TracB"}}, want: "(1): Trac."},
		{name: "nothing was excluded", firstFull: true},
		{
			name: "deleted in Trac before the export", firstFull: true, atExport: rules{names: []string{"Trac"}},
			beforeExport: func(pages map[string]string) { delete(pages, "Trac") },
		},
		{
			name: "author changed in Trac", firstFull: true, atExport: rules{authors: []string{"trac"}},
			beforeExport: func(pages map[string]string) { pages["Start"] = "trac" },
			want:         "(2): Start, Trac.",
		},
		{
			name: "another page failed", firstFull: true, atExport: rules{names: []string{"Trac"}},
			beforeExport: func(pages map[string]string) { pages["Start"] = "broken" },
			want:         "(1): Trac.", failed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pages := map[string]string{"Start": "ann", "Trac": "trac", "TracB": "bob"}
			cfg := fakeTrac(t, pages)
			set := func(r rules) {
				cfg.ExportOptions.WikiExclude, cfg.ExportOptions.WikiExcludeAuthors = r.names, r.authors
			}
			old := filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Trac.v1.md")
			if tt.firstFull {
				if err := Export(cfg, nil); err != nil {
					t.Fatal(err)
				}
			}
			if tt.beforeExport != nil {
				tt.beforeExport(pages)
			}
			set(tt.atExport)
			if err := Export(cfg, nil); (err != nil) != tt.failed {
				t.Fatalf("export: %v", err)
			}
			if _, err := os.Stat(old); (err == nil) != tt.firstFull {
				t.Errorf("the export must leave the files of a page it skips: %v", err)
			}
			if got := importer.IncludedAgainText(cfg); got != "" {
				t.Errorf("right after the export: %q", got)
			}
			set(tt.now)
			if got := importer.IncludedAgainText(cfg); (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if tt.failed {
				return
			}
			if err := Export(cfg, nil); err != nil {
				t.Fatal(err)
			}
			if got := importer.IncludedAgainText(cfg); got != "" {
				t.Errorf("after a new export: %q", got)
			}
		})
	}
}

// An export of an older version has no record, and an interrupted one is
// reported as incomplete already.
func TestIncludedAgainNeedsARecord(t *testing.T) {
	cfg := &config.Config{ProjectDir: t.TempDir()}
	if got := importer.IncludedAgainText(cfg); got != "" {
		t.Errorf("no export.yaml: %q", got)
	}
	for _, record := range []state.Export{{Status: state.StatusCompleted}, {Status: state.StatusRunning}} {
		if err := state.SaveExport(cfg.ProjectDir, record); err != nil {
			t.Fatal(err)
		}
		if got := importer.IncludedAgainText(cfg); got != "" {
			t.Errorf("%s: %q", record.Status, got)
		}
	}
}
