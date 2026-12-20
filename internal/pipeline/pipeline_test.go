package pipeline

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
)

// TestMigrateKeepsFailure: a phase that stops must leave the saved run failed,
// also when a later phase works.
func TestMigrateKeepsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `[]`
		switch r.URL.Path {
		case "/api/v4/projects/1":
			body = `{"id":1,"path_with_namespace":"g/p"}`
		case "/api/v4/version", "/api/v4/user":
			body = `{"version":"19.5.5","id":1}`
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "wiki"), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{ProjectDir: dir}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.ProjectID = srv.URL, "/api/v4", 1
	cfg.ExportOptions.ExportDir = filepath.Join(dir, "data")
	cfg.ImportOptions.UsersFile = filepath.Join(dir, "missing.yaml") // stops the notes phase
	cfg.ImportOptions.ImportNotes, cfg.ImportOptions.ImportWiki = true, true

	if _, err := Migrate(cfg, nil); !errors.Is(err, ErrPhaseFailures) {
		t.Fatalf("err = %v, want ErrPhaseFailures", err)
	}
	run, err := state.Load(filepath.Join(dir, "state", "migration.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	notes, wiki := run.Phases["notes"], run.Phases["wiki"]
	if run.Status != state.StatusFailed || notes.Status != state.StatusFailed || len(notes.Errors) != 1 || wiki.Status != state.StatusCompleted {
		t.Fatalf("run=%s notes=%+v wiki=%+v", run.Status, notes, wiki)
	}
}
