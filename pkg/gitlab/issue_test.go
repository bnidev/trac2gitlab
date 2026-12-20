package gitlab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

func TestListProjectIssuesReadsEveryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		if page == "" || page == "1" {
			page = "1"
			w.Header().Set("X-Next-Page", "2")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `[{"id":%s,"iid":%s}]`, page, page)
	}))
	defer srv.Close()
	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath = srv.URL, "/api/v4"
	client, err := NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := client.ListProjectIssues(1)
	if err != nil || len(issues) != 2 {
		t.Fatalf("%d issues, err %v; want 2", len(issues), err)
	}
}
