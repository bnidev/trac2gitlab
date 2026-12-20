package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeWikiVersion writes one exported revision the way the exporter does:
// <name>.v<N>.json (metadata) next to <name>.v<N>.md (content).
func writeWikiVersion(t *testing.T, dir, name, author, modified string, version int) {
	t.Helper()
	wiki := filepath.Join(dir, "data", "wiki")
	if err := os.MkdirAll(wiki, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := fmt.Sprintf(`{"author":%q,"comment":null,"lastModified":%q,"name":%q,"version":%d}`, author, modified, name, version)
	base := filepath.Join(wiki, fmt.Sprintf("%s.v%d", name, version))
	if err := os.WriteFile(base+".json", []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".md", []byte("# "+name), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newWikiProject(t *testing.T, exportOptions string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "general:\n  log_level: info\n" + exportOptions
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return srv, dir
}

func serve(t *testing.T, srv *Server, method, url, body string) (int, map[string]any) {
	t.Helper()
	req := newRequest(method, url, strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 && strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("bad JSON %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, out
}

func TestWikiSummaryWithoutExport(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	code, body := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body["exists"] != false {
		t.Fatalf("no export must report exists:false, got %v", body)
	}
}

func TestWikiSummary(t *testing.T) {
	srv, dir := newWikiProject(t, "export_options:\n  wiki_exclude_authors: [trac]\n  wiki_exclude: [\"Sand*\"]\n")
	install := "2022-10-18T13:03:29Z"
	for _, n := range []string{"TracGuide", "TracLinks", "TracWiki", "TracTickets", "TracQuery"} {
		writeWikiVersion(t, dir, n, "trac", install, 1)
	}
	// Built-in page that a human edited later: kept, latest author decides.
	writeWikiVersion(t, dir, "WikiStart", "trac", install, 1)
	writeWikiVersion(t, dir, "WikiStart", "alice", "2024-03-01T10:00:00Z", 2)
	writeWikiVersion(t, dir, "notes", "alice", "2023-03-30T08:00:00Z", 1)
	writeWikiVersion(t, dir, "SandBox", "bob", "2023-04-01T08:00:00Z", 1)

	code, body := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body["exists"] != true {
		t.Fatalf("expected exists:true, got %v", body)
	}
	// 5 trac pages + WikiStart + notes + SandBox
	if body["total"] != float64(8) || body["excluded"] != float64(6) || body["kept"] != float64(2) {
		t.Fatalf("counts total/excluded/kept = %v/%v/%v, want 8/6/2", body["total"], body["excluded"], body["kept"])
	}

	pages := map[string]map[string]any{}
	for _, p := range body["pages"].([]any) {
		row := p.(map[string]any)
		pages[row["name"].(string)] = row
	}
	if got := pages["TracGuide"]; got["excluded"] != true || got["reason"] != "author trac" {
		t.Errorf("TracGuide row = %v", got)
	}
	if got := pages["SandBox"]; got["excluded"] != true || got["reason"] != "name matches Sand*" {
		t.Errorf("SandBox row = %v", got)
	}
	if got := pages["WikiStart"]; got["excluded"] != false || got["author"] != "alice" || got["versions"] != float64(2) {
		t.Errorf("WikiStart must be kept by its latest author, got %v", got)
	}

	authors := body["authors"].([]any)
	first := authors[0].(map[string]any)
	if first["author"] != "trac" || first["pages"] != float64(5) || first["excluded"] != true || first["suggested"] != true {
		t.Errorf("first author row = %v, want trac/5 pages/excluded/suggested", first)
	}
	for _, a := range authors[1:] {
		if a.(map[string]any)["suggested"] == true {
			t.Errorf("only the install-day author may be suggested, got %v", a)
		}
	}
}

func TestWikiSuggestionIgnoresEditedAndSmallAuthors(t *testing.T) {
	srv, dir := newWikiProject(t, "")
	// Many pages but spread over several days: not an install burst.
	for i, day := range []string{"01", "02", "03", "04", "05", "06"} {
		writeWikiVersion(t, dir, fmt.Sprintf("p%d", i), "alice", "2024-03-"+day+"T09:00:00Z", 1)
	}
	// Same day, single version, but too few pages to call it an install.
	writeWikiVersion(t, dir, "a", "bob", "2024-04-01T09:00:00Z", 1)
	writeWikiVersion(t, dir, "b", "bob", "2024-04-01T09:00:00Z", 1)

	_, body := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	for _, a := range body["authors"].([]any) {
		if a.(map[string]any)["suggested"] == true {
			t.Errorf("unexpected suggestion: %v", a)
		}
	}
	if body["excluded"] != float64(0) {
		t.Errorf("empty config excludes nothing, got %v", body["excluded"])
	}
}

func TestPutWikiExclusionsWritesOnlyItsKeys(t *testing.T) {
	srv, dir := newWikiProject(t, "export_options:\n  include_wiki: true # keep me\n")
	writeWikiVersion(t, dir, "TracGuide", "trac", "2022-10-18T13:03:29Z", 1)
	writeWikiVersion(t, dir, "notes", "alice", "2023-03-30T08:00:00Z", 1)

	code, _ := serve(t, srv, "PUT", "/api/wiki/exclusions?project=demo",
		`{"exclude":["Trac*"," "],"excludeAuthors":["trac"]}`)
	if code != http.StatusOK {
		t.Fatalf("PUT status %d", code)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "migration.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"include_wiki: true # keep me", "wiki_exclude:", "- Trac*", "wiki_exclude_authors:", "- trac"} {
		if !strings.Contains(text, want) {
			t.Errorf("migration.yaml lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "export_dir") || strings.Contains(text, "users_file") {
		t.Errorf("PUT must not persist resolved paths:\n%s", text)
	}

	_, body := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	if body["excluded"] != float64(1) || body["kept"] != float64(1) {
		t.Fatalf("GET after PUT must reflect the saved rules, got %v", body)
	}
}

func TestPutWikiExclusionsRejectsBadPattern(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	code, _ := serve(t, srv, "PUT", "/api/wiki/exclusions?project=demo", `{"exclude":["[unclosed"],"excludeAuthors":[]}`)
	if code != http.StatusBadRequest {
		t.Fatalf("an invalid glob must be a 400, got %d", code)
	}
}

func TestWikiPreviewAppliesDraftWithoutWriting(t *testing.T) {
	srv, dir := newWikiProject(t, "export_options:\n  include_wiki: true\n")
	writeWikiVersion(t, dir, "TracGuide", "trac", "2022-10-18T13:03:29Z", 1)
	writeWikiVersion(t, dir, "TracLinks", "trac", "2022-10-18T13:03:29Z", 1)
	writeWikiVersion(t, dir, "notes", "alice", "2023-03-30T08:00:00Z", 1)
	before, err := os.ReadFile(filepath.Join(dir, "migration.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	code, body := serve(t, srv, "POST", "/api/wiki/preview?project=demo", `{"exclude":[],"excludeAuthors":["TRAC"]}`)
	if code != http.StatusOK {
		t.Fatalf("preview status %d", code)
	}
	if body["excluded"] != float64(2) || body["kept"] != float64(1) {
		t.Fatalf("draft author rule must exclude 2 of 3, got excluded=%v kept=%v", body["excluded"], body["kept"])
	}
	for _, a := range body["authors"].([]any) {
		row := a.(map[string]any)
		if row["author"] == "trac" && row["excluded"] != true {
			t.Errorf("trac row must show the draft rule, got %v", row)
		}
	}

	after, _ := os.ReadFile(filepath.Join(dir, "migration.yaml"))
	if string(before) != string(after) {
		t.Fatalf("preview must not touch migration.yaml:\n%s", after)
	}
	_, saved := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	if saved["excluded"] != float64(0) {
		t.Fatalf("saved rules must be unchanged by a preview, got %v", saved["excluded"])
	}
}

func TestWikiPatternCheck(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	cases := []struct {
		body  string
		valid bool
	}{
		{`{"pattern":"Trac*"}`, true},
		{`{"pattern":"[abc"}`, false},
		{`{"pattern":"Trac\\"}`, false},
	}
	for _, tc := range cases {
		code, body := serve(t, srv, "POST", "/api/wiki/pattern", tc.body)
		if code != http.StatusOK {
			t.Fatalf("%s: status %d", tc.body, code)
		}
		if body["ok"] != tc.valid {
			t.Errorf("%s: ok = %v, want %v", tc.body, body["ok"], tc.valid)
		}
		if !tc.valid && body["error"] == "" {
			t.Errorf("%s: a refused pattern needs a message", tc.body)
		}
	}
}

// A bad pattern already saved in migration.yaml must not lock the panel:
// summary and preview still answer, and name the bad pattern so the user can
// remove it.
func TestWikiSavedBadPatternKeepsPanelUsable(t *testing.T) {
	srv, dir := newWikiProject(t, "export_options:\n  wiki_exclude: [\"[abc\", \"Sand*\"]\n")
	writeWikiVersion(t, dir, "SandBox", "bob", "2023-04-01T08:00:00Z", 1)
	writeWikiVersion(t, dir, "notes", "alice", "2023-03-30T08:00:00Z", 1)

	invalid := func(body map[string]any) []string {
		var out []string
		for _, v := range body["invalidExclude"].([]any) {
			row := v.(map[string]any)
			if row["error"] == "" {
				t.Errorf("invalid row without a message: %v", row)
			}
			out = append(out, row["pattern"].(string))
		}
		return out
	}

	code, body := serve(t, srv, "GET", "/api/wiki?project=demo", "")
	if code != http.StatusOK {
		t.Fatalf("GET status %d", code)
	}
	if got := invalid(body); len(got) != 1 || got[0] != "[abc" {
		t.Fatalf("GET invalidExclude = %v, want [[abc]", got)
	}
	if body["excluded"] != float64(1) {
		t.Errorf("valid patterns still apply, got excluded=%v", body["excluded"])
	}

	code, body = serve(t, srv, "POST", "/api/wiki/preview?project=demo", `{"exclude":["[abc","Sand*"],"excludeAuthors":["alice"]}`)
	if code != http.StatusOK {
		t.Fatalf("preview with a saved bad pattern must still answer, got %d", code)
	}
	if body["excluded"] != float64(2) {
		t.Errorf("preview must apply the other rules, got excluded=%v", body["excluded"])
	}
	if got := invalid(body); len(got) != 1 || got[0] != "[abc" {
		t.Errorf("preview invalidExclude = %v, want [[abc]", got)
	}
}

func TestPutWikiExclusionsNamesBadPattern(t *testing.T) {
	srv, _ := newWikiProject(t, "")
	req := newRequest("PUT", "/api/wiki/exclusions?project=demo", strings.NewReader(`{"exclude":["Trac*","[abc"],"excludeAuthors":[]}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "[abc") {
		t.Fatalf("PUT must be a 400 naming the pattern, got %d %q", rec.Code, rec.Body.String())
	}
}
