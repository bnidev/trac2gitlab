package exporter

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// TestExportTicketsReportsLostTicket guards against a ticket vanishing: one
// failed request must fail the export, name the ticket and keep the others.
func TestExportTicketsReportsLostTicket(t *testing.T) {
	const when = `<value><dateTime.iso8601>20200102T03:04:05</dateTime.iso8601></value>`
	list := func(values string) string {
		return `<?xml version="1.0"?><methodResponse><params><param><value><array><data>` + values +
			`</data></array></value></param></params></methodResponse>`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		w.Header().Set("Content-Type", "text/xml")
		switch {
		case strings.Contains(body, "ticket.query"):
			_, _ = io.WriteString(w, list(`<value><int>1</int></value><value><int>2</int></value>`))
		case strings.Contains(body, "ticket.get<") && strings.Contains(body, "<int>2</int>"):
			http.Error(w, "boom", http.StatusInternalServerError)
		case strings.Contains(body, "ticket.get<"):
			_, _ = io.WriteString(w, list(`<value><int>1</int></value>`+when+when+`<value><struct></struct></value>`))
		default:
			_, _ = io.WriteString(w, list(""))
		}
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
	cfg.ExportOptions.ExportDir = t.TempDir()
	client, err := trac.NewTracClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ExportTickets(client, cfg)
	if err == nil || !strings.Contains(err.Error(), "1 not exported") || !strings.Contains(err.Error(), "ticket #2") {
		t.Fatalf("err = %v, want ticket #2 named", err)
	}
	files, _ := filepath.Glob(filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "*.json"))
	if len(files) != 1 {
		t.Fatalf("exported files = %v, want ticket 1 only", files)
	}
	if _, err := os.Stat(files[0]); err != nil {
		t.Fatal(err)
	}
}
