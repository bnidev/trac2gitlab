// Package state tracks migration phase progress.
package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
)

type Phase struct {
	Status    string `yaml:"status"`
	Total     int    `yaml:"total"`
	Completed int    `yaml:"completed"`
	Failed    int    `yaml:"failed"`
	Skipped   int    `yaml:"skipped,omitempty"`
	// SkipReason says what was skipped and why. Older versions did not record it.
	SkipReason string   `yaml:"skip_reason,omitempty"`
	Errors     []string `yaml:"errors,omitempty"`
}

// Target is the GitLab project a run writes to.
type Target struct {
	Key  string `yaml:"key"` // importer.TargetKey: survives a rename or a move to https
	URL  string `yaml:"url"` // GitLab base URL
	ID   int    `yaml:"id"`
	Path string `yaml:"path"`
}

type Migration struct {
	Status     string            `yaml:"status"`
	DryRun     bool              `yaml:"dry_run"`
	StartedAt  time.Time         `yaml:"started_at"`
	FinishedAt *time.Time        `yaml:"finished_at,omitempty"`
	Phases     map[string]*Phase `yaml:"phases,omitempty"`
	// Target and ExportStartedAt say where a real run wrote and which export it
	// imported. Dry-runs and runs from older versions have neither.
	Target          *Target    `yaml:"target,omitempty" json:",omitempty"`
	ExportStartedAt *time.Time `yaml:"export_started_at,omitempty" json:",omitempty"`
	// LastExecute keeps the last real run while the fields above hold a newer
	// dry-run, so a preview never hides what was written to GitLab. It is nil
	// when the fields above are the last real run themselves.
	LastExecute *Migration `yaml:"last_execute,omitempty" json:",omitempty"`
}

func New(dryRun bool) *Migration {
	return &Migration{
		Status:    StatusPending,
		DryRun:    dryRun,
		StartedAt: time.Now().UTC(),
		Phases:    make(map[string]*Phase),
	}
}

// LastExecuteRun returns the last real (non-dry-run) run, or nil when there
// has been none.
func (m *Migration) LastExecuteRun() *Migration {
	if m.DryRun {
		return m.LastExecute
	}
	if m.Status == StatusPending && len(m.Phases) == 0 {
		return nil
	}
	return m
}

// RanOn reports whether the run wrote to current. A run from an older version
// has no target and counts as current's, as its note and upload records do.
func (m *Migration) RanOn(current Target) bool {
	return m.Target.matches(current)
}

// matches reports whether a recorded target is current. The key decides when
// current has one, else the URL and the project's ID or path. Nil, a record
// without a target, matches any.
func (t *Target) matches(current Target) bool {
	switch {
	case t == nil:
		return true
	case current.Key != "":
		return current.Key == t.Key
	case current.URL != t.URL:
		return false
	case current.ID > 0:
		return current.ID == t.ID
	default:
		return strings.EqualFold(current.Path, t.Path)
	}
}

// RanWith reports whether the run imported the export that started at current
// (nil when no export was recorded). A run that did not record its export
// counts unless the export started after the run finished.
func (m *Migration) RanWith(current *time.Time) bool {
	switch {
	case current == nil:
		return true
	case m.ExportStartedAt != nil:
		return m.ExportStartedAt.Equal(*current)
	default:
		return m.FinishedAt == nil || !current.After(*m.FinishedAt)
	}
}

// Begin returns the record for a new run, started from the saved state.
// A dry-run starts fresh and carries the last real run along as LastExecute.
// A real run continues the last real run's record, so a dry-run's counts never
// count as real progress.
func Begin(saved *Migration, dryRun bool) *Migration {
	last := saved.LastExecuteRun()
	if dryRun {
		run := New(true)
		if last != nil {
			copied := *last
			copied.LastExecute = nil
			run.LastExecute = &copied
		}
		return run
	}
	if last == nil {
		run := New(false)
		run.Status = StatusRunning
		return run
	}
	run := *last
	run.LastExecute = nil
	run.Status = StatusRunning
	if run.Phases == nil {
		run.Phases = make(map[string]*Phase)
	}
	return &run
}

func Load(path string) (*Migration, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Migration{Status: StatusPending, Phases: make(map[string]*Phase)}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state %q: %w", path, err)
	}
	var m Migration
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse state %q: %w", path, err)
	}
	if m.Phases == nil {
		m.Phases = make(map[string]*Phase)
	}
	return &m, nil
}

func (m *Migration) Save(path string) error {
	data, err := yaml.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace state: %w", err)
	}
	return nil
}

func (m *Migration) StartPhase(name string) {
	if m.StartedAt.IsZero() {
		m.StartedAt = time.Now().UTC()
	}
	m.Phases[name] = &Phase{Status: StatusRunning}
}

func (m *Migration) FinishPhase(name string, total, completed, failed, skipped int, skipReason string, errs []string) {
	phase := m.Phases[name]
	if phase == nil {
		phase = &Phase{}
		m.Phases[name] = phase
	}
	phase.Total = total
	phase.Completed = completed
	phase.Failed = failed
	phase.Skipped = skipped
	phase.SkipReason = skipReason
	phase.Errors = errs
	if failed > 0 {
		phase.Status = StatusFailed
	} else {
		phase.Status = StatusCompleted
	}
}

// Finish ends the run. failed means at least one phase of this run failed.
func (m *Migration) Finish(failed bool) {
	now := time.Now().UTC()
	m.FinishedAt = &now
	m.Status = StatusCompleted
	if failed {
		m.Status = StatusFailed
	}
}
