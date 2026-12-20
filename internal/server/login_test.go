package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

func TestSavedLogins(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := config.CreateDefaultConfig(dir); err != nil {
		t.Fatal(err)
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string) int {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newRequest("PUT", "/api/project/connection?project=demo", strings.NewReader(body)))
		return rec.Code
	}
	load := func() config.Config {
		t.Helper()
		cfg, err := config.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if code := put(`{"tracUser":"u","tracPassword":" \"p' ","tracGateUser":"gu","tracGatePass":"gp","gitlabGateUser":"hu","gitlabGatePass":"hp"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if got := load().Trac.Password; got != ` "p' ` {
		t.Fatalf("password changed to %q", got)
	}
	put(`{"tracUser":"u","tracPassword":""}`) // no gate fields, blank password: keep
	if c := load(); c.Trac.Password == "" || c.Trac.HtaccessUser != "gu" || c.GitLab.HtaccessPass != "hp" {
		t.Fatal("a login was lost although nothing cleared it")
	}
	// Test must try without the login before it is saved.
	cfg := load()
	if changed, err := overlayForm(newRequest("POST", "/", strings.NewReader(`{"tracGateUser":""}`)), &cfg, "trac"); err != nil || !changed || cfg.Trac.HtaccessPass != "" || cfg.Trac.Username != "u" {
		t.Fatalf("test overlay: changed=%v err=%v", changed, err)
	}
	put(`{"tracUser":"","tracGateUser":"","gitlabGateUser":""}`)
	if c := load(); c.Trac.Username+c.Trac.Password+c.Trac.HtaccessUser+c.Trac.HtaccessPass+c.GitLab.HtaccessUser+c.GitLab.HtaccessPass != "" {
		t.Fatal("cleared logins are still stored")
	}
	if code := put(`{"tracPassword":"a\nGITLAB_URL=http://evil"}`); code == http.StatusOK {
		t.Fatal("a line break in a password was accepted")
	}
}

func TestProjectReportsValidationVerdict(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := config.CreateDefaultConfig(dir); err != nil {
		t.Fatal(err)
	}
	if got := ListProjects(root)[0].ValidationVerdict; got != "" {
		t.Fatalf("no report: %q", got)
	}
	_ = os.MkdirAll(filepath.Join(dir, "reports"), 0755)
	if err := os.WriteFile(filepath.Join(dir, "reports", "validation.md"), []byte("# V\n\nSTATUS: FAIL\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := ListProjects(root)[0].ValidationVerdict; got != "FAIL" {
		t.Fatalf("verdict = %q", got)
	}
}
