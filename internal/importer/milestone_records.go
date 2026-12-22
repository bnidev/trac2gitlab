package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// milestoneRecord is a milestone this migration created. GitLab keeps nothing on
// a milestone that tells it apart from one somebody else made.
type milestoneRecord struct {
	Name string `json:"name"`
	// MilestoneID is 0 from just before the milestone is created until GitLab's
	// answer is recorded.
	MilestoneID int64  `json:"milestone_id"`
	Target      string `json:"target"`
}

type milestoneMapping struct {
	Milestones []milestoneRecord `json:"milestones"`
}

func milestoneRecordsPath(cfg *config.Config) string {
	return filepath.Join(cfg.ExportOptions.ExportDir, "trac-milestones.json")
}

// pending returns the record of a milestone whose creation was not confirmed.
func (m *milestoneMapping) pending(target, name string) *milestoneRecord {
	for i := range m.Milestones {
		if r := &m.Milestones[i]; r.MilestoneID == 0 && r.Target == target && r.Name == name {
			return r
		}
	}
	return nil
}

// owns reports whether this migration created the milestone. An unconfirmed one
// counts only while it still has the text and due date it was created with:
// closing it is a separate step the run may not have reached.
func (m *milestoneMapping) owns(target string, existing *gitlab.Milestone, update *gitlab.UpdateMilestoneOptions) bool {
	for _, r := range m.Milestones {
		if r.Target == target && r.MilestoneID == existing.ID {
			return true
		}
	}
	return m.pending(target, existing.Title) != nil &&
		(update == nil || update.Description == nil && update.DueDate == nil)
}

// loadMilestoneMapping returns fs.ErrNotExist when no run has written the file.
func loadMilestoneMapping(cfg *config.Config) (*milestoneMapping, error) {
	path := milestoneRecordsPath(cfg)
	data, err := os.ReadFile(path)
	if err != nil {
		return &milestoneMapping{}, fmt.Errorf("read milestone mapping %q: %w", path, err)
	}
	var mapping milestoneMapping
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("parse milestone mapping %q: %w", path, err)
	}
	return &mapping, nil
}

func saveMilestoneMapping(cfg *config.Config, mapping *milestoneMapping) error {
	data, err := json.MarshalIndent(mapping, "", "  ")
	if err != nil {
		return fmt.Errorf("encode milestone mapping: %w", err)
	}
	path := milestoneRecordsPath(cfg)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create milestone mapping directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write milestone mapping: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace milestone mapping: %w", err)
	}
	return nil
}

// readMilestones returns the exported milestones that are still in Trac.
func readMilestones(cfg *config.Config) ([]milestoneInput, error) {
	milestones, err := readMilestoneFiles(cfg)
	in := LoadInTrac(cfg)
	return slices.DeleteFunc(milestones, func(m milestoneInput) bool { return in.milestoneGone(m.Name) }), err
}

// readMilestoneFiles returns all exported milestones, those that are gone too.
func readMilestoneFiles(cfg *config.Config) ([]milestoneInput, error) {
	files, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "milestones"), ".json", os.Stderr)
	if err != nil {
		return nil, fmt.Errorf("failed to read milestones from directory: %w", err)
	}
	milestones := make([]milestoneInput, 0, len(files))
	for _, data := range files {
		var input milestoneInput
		if err := json.Unmarshal(data, &input); err != nil {
			return nil, fmt.Errorf("failed to unmarshal milestone data: %w", err)
		}
		milestones = append(milestones, input)
	}
	return milestones, nil
}

// targetMilestones holds what decides whose a milestone in the target is.
type targetMilestones struct {
	target   string
	exported []milestoneInput
	byTitle  map[string]*gitlab.Milestone
	records  *milestoneMapping
	recorded bool // the records come from the file
}

// loadTargetMilestones only reads. present is the number of exported tickets
// that are already in the target.
func loadTargetMilestones(client *gitlab.Client, cfg *config.Config, projectID any, present int) (*targetMilestones, error) {
	m := &targetMilestones{byTitle: make(map[string]*gitlab.Milestone)}
	var err error
	if m.exported, err = readMilestones(cfg); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	project, err := client.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	m.target = TargetKey(project)
	existing, err := client.ListMilestones(projectID)
	if err != nil {
		return nil, fmt.Errorf("list existing milestones: %w", err)
	}
	for _, milestone := range existing {
		m.byTitle[milestone.Title] = milestone
	}

	m.records, err = loadMilestoneMapping(cfg)
	if err == nil {
		m.recorded = true
		return m, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// Older versions kept no records. Their milestones are in the target when
	// the tickets are and the saved state has a milestone phase.
	if present == 0 {
		return m, nil
	}
	saved, err := state.Load(filepath.Join(cfg.ProjectDir, "state", "migration.yaml"))
	if err != nil {
		return nil, err
	}
	run := saved.LastExecuteRun()
	if run == nil {
		run = saved // v0.1.0 replaced the real run's record with a newer dry-run's
	}
	if run.Phases["milestones"] == nil {
		return m, nil
	}
	all, err := readMilestoneFiles(cfg)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, input := range all {
		if milestone := m.byTitle[input.Name]; milestone != nil {
			m.records.Milestones = append(m.records.Milestones, milestoneRecord{Name: input.Name, MilestoneID: milestone.ID, Target: m.target})
		}
	}
	return m, nil
}

// foreignMilestones lists milestones a run would change although this migration
// did not create them.
func foreignMilestones(client *gitlab.Client, cfg *config.Config, projectID any, present int) ([]string, error) {
	m, err := loadTargetMilestones(client, cfg, projectID, present)
	if err != nil {
		return nil, err
	}
	var foreign []string
	for _, input := range m.exported {
		existing := m.byTitle[input.Name]
		if existing == nil {
			continue
		}
		update, err := milestoneUpdate(existing, input)
		if err != nil {
			return nil, err
		}
		if update != nil && !m.records.owns(m.target, existing, update) {
			foreign = append(foreign, fmt.Sprintf("milestone %q", input.Name))
		}
	}
	return foreign, nil
}

// StartMilestoneRecords makes sure the milestone records exist before a real
// run, taking over the milestones an older version created. Call it after
// CheckTarget, with its ticket count.
func StartMilestoneRecords(client *gitlab.Client, cfg *config.Config, projectID any, present int) error {
	m, err := loadTargetMilestones(client, cfg, projectID, present)
	if err != nil || m.recorded {
		return err
	}
	return saveMilestoneMapping(cfg, m.records)
}
