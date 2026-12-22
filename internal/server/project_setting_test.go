package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// Typing the ID into the form replaces a path that is also set, as saving does,
// so the connection test does not report two different projects.
func TestOverlayFormIDReplacesPath(t *testing.T) {
	cfg := config.Config{}
	cfg.GitLab.Project, cfg.GitLab.ProjectID = "team/b", 1
	r := httptest.NewRequest("POST", "/api/test/gitlab", strings.NewReader(`{"gitlabProject":"1"}`))
	if _, err := overlayForm(r, &cfg, "gitlab"); err != nil {
		t.Fatal(err)
	}
	if cfg.GitLab.ProjectID != 1 || cfg.GitLab.Project != "" {
		t.Fatalf("project %q, ID %d", cfg.GitLab.Project, cfg.GitLab.ProjectID)
	}
}
