package trac

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// warningMarkup is Trac text the converter keeps with a warning.
const warningMarkup = "= Title = #anchor"

// fakeTrac answers XML-RPC calls by method name with the given <value> XML.
func fakeTrac(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		for method, value := range answers {
			if strings.Contains(string(body), "<methodName>"+method+"</methodName>") {
				w.Header().Set("Content-Type", "text/xml")
				_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><methodResponse><params><param>%s</param></params></methodResponse>`, value)
				return
			}
		}
		t.Errorf("unexpected call: %s", body)
		http.Error(w, "unexpected", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	var cfg config.Config
	cfg.Trac.BaseURL, cfg.Trac.RPCPath = srv.URL, "/xmlrpc"
	client, err := NewTracClient(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func str(s string) string { return "<value><string>" + s + "</string></value>" }

func change(field, old, new string) string {
	return "<value><array><data>" +
		"<value><dateTime.iso8601>20220101T10:00:00</dateTime.iso8601></value>" +
		str("jdoe") + str(field) + str(old) + str(new) +
		"<value><int>1</int></value></data></array></value>"
}

func collect(c *Client) func() []ConversionWarning {
	var mu sync.Mutex
	var got []ConversionWarning
	c.SetConversionWarningHandler(func(w ConversionWarning) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, w)
	})
	return func() []ConversionWarning {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func TestConversionWarningsReportImportedText(t *testing.T) {
	tests := []struct {
		name string
		call func(c *Client) error
		resp map[string]string
		want []ConversionWarning
	}{
		{
			name: "comment text, not its number or other fields",
			call: func(c *Client) error { _, err := c.GetTicketHistory(12); return err },
			resp: map[string]string{"ticket.changeLog": "<value><array><data>" +
				change("comment", "2.3", warningMarkup) +
				change("description", warningMarkup, warningMarkup) +
				change("summary", warningMarkup, warningMarkup) +
				"</data></array></value>"},
			want: []ConversionWarning{{Ticket: 12, Field: FieldComment, Comment: "3", Message: `heading anchor "#anchor" dropped: GitLab makes its own anchors`}},
		},
		{
			name: "ticket description",
			call: func(c *Client) error { _, err := c.GetTicket(5); return err },
			resp: map[string]string{
				"ticket.get": "<value><array><data><value><int>5</int></value>" +
					"<value><dateTime.iso8601>20220101T10:00:00</dateTime.iso8601></value>" +
					"<value><dateTime.iso8601>20220101T10:00:00</dateTime.iso8601></value>" +
					"<value><struct><member><name>description</name>" + str(warningMarkup) + "</member></struct></value>" +
					"</data></array></value>",
				"ticket.listAttachments": "<value><array><data></data></array></value>",
				"ticket.changeLog":       "<value><array><data></data></array></value>",
			},
			want: []ConversionWarning{{Ticket: 5, Field: FieldDescription, Message: `heading anchor "#anchor" dropped: GitLab makes its own anchors`}},
		},
		{
			name: "latest wiki page version",
			call: func(c *Client) error { _, err := c.GetWikiPageVersion("Start", 4, true); return err },
			resp: map[string]string{"wiki.getPage": str(warningMarkup)},
			want: []ConversionWarning{{Page: "Start", Version: 4, Field: FieldPage, Message: `heading anchor "#anchor" dropped: GitLab makes its own anchors`}},
		},
		{
			name: "older wiki page version, not imported",
			call: func(c *Client) error { _, err := c.GetWikiPageVersion("Start", 1, false); return err },
			resp: map[string]string{"wiki.getPage": str(warningMarkup)},
		},
		{
			name: "clean text",
			call: func(c *Client) error { _, err := c.GetWikiPageVersion("Start", 2, true); return err },
			resp: map[string]string{"wiki.getPage": str("= Title =")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fakeTrac(t, tt.resp)
			got := collect(c)
			if err := tt.call(c); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got(), tt.want) {
				t.Errorf("warnings:\n got %+v\nwant %+v", got(), tt.want)
			}
		})
	}
}

func TestCommentNumber(t *testing.T) {
	for in, want := range map[string]string{"3": "3", "2.3": "3", "1.2.10": "10", "": ""} {
		if got := commentNumber(in); got != want {
			t.Errorf("commentNumber(%q) = %q, want %q", in, got, want)
		}
	}
}
