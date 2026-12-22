package state

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// Validation records which GitLab project reports/validation.md is about and
// when the comparison started. Target is nil for a report from an older version.
type Validation struct {
	Target    *Target   `yaml:"target"`
	StartedAt time.Time `yaml:"started_at"`
}

func validationPath(projectDir string) string {
	return filepath.Join(projectDir, "state", "validation.yaml")
}

// SaveValidation writes state/validation.yaml. Call it after the report is
// written, so a new record never vouches for an old report.
func SaveValidation(projectDir string, v Validation) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode validation state: %w", err)
	}
	path := validationPath(projectDir)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	if err := os.WriteFile(path+".tmp", data, 0644); err != nil {
		return fmt.Errorf("write validation state: %w", err)
	}
	return os.Rename(path+".tmp", path)
}

// LoadValidation returns the record of the last validation, or nil without a
// report. A report without a readable record dates from its file time.
func LoadValidation(projectDir string) *Validation {
	report, err := os.Stat(filepath.Join(projectDir, "reports", "validation.md"))
	if err != nil {
		return nil
	}
	if data, err := os.ReadFile(validationPath(projectDir)); err == nil {
		var v Validation
		if yaml.Unmarshal(data, &v) == nil && v.Target != nil && !v.StartedAt.IsZero() {
			return &v
		}
	}
	return &Validation{StartedAt: report.ModTime()}
}

// Outdated says why the result no longer counts, or "" when it does. It counts
// for the GitLab project it checked, until a newer export or real run. last is
// the last real run, if any; export is the start of the last export; current is
// the configured target, nil when unknown. A result without a target belongs to
// the project the last real run wrote to, or to any project without such a run.
func (v *Validation) Outdated(last *Migration, export *time.Time, current *Target) string {
	target := v.Target
	if target == nil && last != nil {
		target = last.Target
	}
	switch {
	case current != nil && !target.matches(*current):
		return fmt.Sprintf("It checked another GitLab project: %s on %s.", target.Path, target.URL)
	case export != nil && export.After(v.StartedAt):
		return "The Trac export is newer than this result."
	case last != nil && last.Status == StatusRunning:
		return "The last execute did not finish."
	case last != nil && last.FinishedAt != nil && last.FinishedAt.After(v.StartedAt):
		return "The last execute is newer than this result."
	default:
		return ""
	}
}
