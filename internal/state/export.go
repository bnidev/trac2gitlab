package state

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// Export records how the last Trac export ended, so an incomplete one is still
// known after a restart. A leftover "running" means it was interrupted.
type Export struct {
	Status     string     `yaml:"status"`
	StartedAt  time.Time  `yaml:"started_at"`
	FinishedAt *time.Time `yaml:"finished_at,omitempty"`
	Error      string     `yaml:"error,omitempty"`
	// WikiExcluded are the wiki pages the export left out because of the
	// exclusion rules it ran with. Older versions did not record them.
	WikiExcluded []ExcludedPage `yaml:"wiki_excluded,omitempty"`
}

// ExcludedPage is a wiki page and its latest author in Trac.
type ExcludedPage struct {
	Name   string `yaml:"name"`
	Author string `yaml:"author"`
}

func exportPath(projectDir string) string {
	return filepath.Join(projectDir, "state", "export.yaml")
}

// SaveExport writes state/export.yaml.
func SaveExport(projectDir string, e Export) error {
	data, err := yaml.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode export state: %w", err)
	}
	path := exportPath(projectDir)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	if err := os.WriteFile(path+".tmp", data, 0644); err != nil {
		return fmt.Errorf("write export state: %w", err)
	}
	return os.Rename(path+".tmp", path)
}

// ExportWikiExcluded returns the wiki pages the last export left out. It is nil
// when they were not recorded or the record cannot be read.
func ExportWikiExcluded(projectDir string) []ExcludedPage {
	data, err := os.ReadFile(exportPath(projectDir))
	if err != nil {
		return nil
	}
	var e Export
	if yaml.Unmarshal(data, &e) != nil {
		return nil
	}
	return e.WikiExcluded
}

// ExportStartedAt identifies the last export by its start time. It is nil when
// no export was recorded or the record cannot be read.
func ExportStartedAt(projectDir string) *time.Time {
	data, err := os.ReadFile(exportPath(projectDir))
	if err != nil {
		return nil
	}
	var e Export
	if yaml.Unmarshal(data, &e) != nil || e.StartedAt.IsZero() {
		return nil
	}
	return &e.StartedAt
}

// ExportProblem says why the last export is incomplete, or "" when it finished
// or was made before exports were recorded.
func ExportProblem(projectDir string) string {
	data, err := os.ReadFile(exportPath(projectDir))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		return "state/export.yaml cannot be read: " + err.Error()
	}
	var e Export
	if err := yaml.Unmarshal(data, &e); err != nil {
		return "state/export.yaml does not parse: " + err.Error()
	}
	switch e.Status {
	case StatusCompleted:
		return ""
	case StatusFailed:
		return e.Error
	default:
		return "the export was interrupted"
	}
}
