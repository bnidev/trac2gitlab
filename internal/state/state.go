// Package state tracks migration phase progress.
package state

import (
	"fmt"
	"os"
	"path/filepath"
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
	Status    string   `yaml:"status"`
	Total     int      `yaml:"total"`
	Completed int      `yaml:"completed"`
	Failed    int      `yaml:"failed"`
	Skipped   int      `yaml:"skipped,omitempty"`
	Errors    []string `yaml:"errors,omitempty"`
}

type Migration struct {
	Status     string            `yaml:"status"`
	DryRun     bool              `yaml:"dry_run"`
	StartedAt  time.Time         `yaml:"started_at"`
	FinishedAt *time.Time        `yaml:"finished_at,omitempty"`
	Phases     map[string]*Phase `yaml:"phases,omitempty"`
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

func (m *Migration) FinishPhase(name string, total, completed, failed, skipped int, errs []string) {
	phase := m.Phases[name]
	if phase == nil {
		phase = &Phase{}
		m.Phases[name] = phase
	}
	phase.Total = total
	phase.Completed = completed
	phase.Failed = failed
	phase.Skipped = skipped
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
