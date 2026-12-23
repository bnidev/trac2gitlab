package exporter

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// TestExportWikiReportsLatestVersionOnly: only the latest page version is
// imported, so warnings of older versions are not reported.
func TestExportWikiReportsLatestVersionOnly(t *testing.T) {
	tests := []struct {
		name     string
		versions []string // page text per version, from 1
		want     int
	}{
		{"warning only in an old version", []string{"= Old = #old", "= New ="}, 0},
		{"warning in the latest version", []string{"= Old =", "= New = #new"}, 1},
	}
	method := regexp.MustCompile(`<methodName>([^<]+)</methodName>`)
	version := regexp.MustCompile(`<(?:int|i4|i8)>(\d+)</`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				v := len(tt.versions)
				if m := version.FindSubmatch(body); m != nil {
					_, _ = fmt.Sscan(string(m[1]), &v)
				}
				var value string
				switch string(method.FindSubmatch(body)[1]) {
				case "wiki.getAllPages":
					value = `<array><data><value><string>Start</string></value></data></array>`
				case "wiki.getPageInfo":
					value = fmt.Sprintf(`<struct><member><name>name</name><value><string>Start</string></value></member><member><name>version</name><value><int>%d</int></value></member><member><name>author</name><value><string>jdoe</string></value></member></struct>`, v)
				case "wiki.getPage":
					value = "<string>" + tt.versions[v-1] + "</string>"
				case "wiki.listAttachments":
					value = `<array><data></data></array>`
				default:
					t.Errorf("unexpected call: %s", body)
				}
				w.Header().Set("Content-Type", "text/xml")
				_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><methodResponse><params><param><value>%s</value></param></params></methodResponse>`, value)
			}))
			defer srv.Close()

			var cfg config.Config
			cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
			cfg.ExportOptions.ExportDir = t.TempDir()
			client, err := trac.NewTracClient(&cfg)
			if err != nil {
				t.Fatal(err)
			}
			var warnings ConversionWarnings
			client.SetConversionWarningHandler(warnings.Add)
			if _, _, err := ExportWiki(client, &cfg); err != nil {
				t.Fatal(err)
			}
			got, err := warnings.Write(cfg.ExportOptions.ExportDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tt.want {
				t.Fatalf("warnings = %+v, want %d", got, tt.want)
			}
			if tt.want > 0 && got[0].Version != int64(len(tt.versions)) {
				t.Errorf("warning from version %d, want the latest", got[0].Version)
			}
		})
	}
}
