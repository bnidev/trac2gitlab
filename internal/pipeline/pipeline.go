// Package pipeline runs the export and migrate orchestrations shared by the
// CLI and the web wizard, so both front-ends execute the same steps.
package pipeline

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// Progress receives what a run is doing. It may be nil, and so may each of
// its fields.
type Progress struct {
	// Line receives one human-readable line when a step starts and ends.
	Line func(line string)
	// Step receives the live state of an export step or import phase: all
	// enabled steps as pending when the run starts, then the running step's
	// counter, then its result. It may be called from several goroutines.
	Step func(Step)
}

// Step is the live state of one export step or import phase. Done counts the
// objects handled so far; once the step has ended it is the completed count.
type Step struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // pending | running | completed | failed
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Failed  int    `json:"failed,omitempty"`
	Skipped int    `json:"skipped,omitempty"`
	// SkipReason says what was skipped and why.
	SkipReason string `json:"skipReason,omitempty"`
}

func (p *Progress) emit(format string, args ...any) {
	if p != nil && p.Line != nil {
		p.Line(fmt.Sprintf(format, args...))
	}
}

func (p *Progress) step(s Step) {
	if p != nil && p.Step != nil {
		p.Step(s)
	}
}

// pending reports every enabled step as not started yet.
func (p *Progress) pending(names []string) {
	for _, name := range names {
		p.step(Step{Name: name, Status: state.StatusPending})
	}
}

// track reports name as running and routes cfg's per-object counter to
// p.Step until stop is called. stop returns the last counter seen, for export
// steps that return no result. The counter is not written to
// state/migration.yaml, so it adds no disk I/O per object.
func (p *Progress) track(cfg *config.Config, name string) (stop func() (done, total int)) {
	p.step(Step{Name: name, Status: state.StatusRunning})
	var mu sync.Mutex
	var last Step
	prev := cfg.Progress
	cfg.Progress = func(done, total int) {
		mu.Lock()
		defer mu.Unlock()
		last = Step{Name: name, Status: state.StatusRunning, Done: done, Total: total}
		p.step(last)
	}
	return func() (int, int) {
		cfg.Progress = prev
		mu.Lock()
		defer mu.Unlock()
		return last.Done, last.Total
	}
}

// ErrPhaseFailures reports that migrate finished but at least one phase
// failed or had failed objects. Details are in state/migration.yaml.
var ErrPhaseFailures = errors.New("migration completed with errors; see state/migration.yaml")

// makeMappingDir creates the folder of the changeset mapping, so the user can
// copy the file there after the export. It creates one folder in the project and
// nothing outside it. Errors are ignored: the export does not need the folder,
// and the wizard says when it is missing.
func makeMappingDir(cfg *config.Config) {
	rel, err := filepath.Rel(cfg.ProjectDir, filepath.Dir(cfg.References.ChangesetsFile))
	if err != nil || !cfg.References.Enabled {
		return
	}
	root, err := os.OpenRoot(cfg.ProjectDir) // also refuses links that lead outside
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	_ = root.Mkdir(rel, 0o755)
}

// logGone says what is in data/ but not used, because it is gone from Trac.
func logGone(cfg *config.Config, progress *Progress) {
	gone, doubt, err := importer.GoneText(cfg)
	if err != nil {
		slog.Warn("Could not check what is gone from Trac", "errorMsg", err)
	}
	if gone != "" {
		slog.Info(gone)
		progress.emit("%s", gone)
	}
	if doubt != "" {
		slog.Warn(doubt)
		progress.emit("%s", doubt)
	}
}

// Export runs the read-only Trac export into the configured export dir.
// A failed step or object does not stop the rest, but the export then returns
// an error and is recorded as incomplete in state/export.yaml.
func Export(cfg *config.Config, progress *Progress) error {
	client, err := trac.NewTracClient(cfg)
	if err != nil {
		return fmt.Errorf("create Trac client: %w", err)
	}
	if err := client.ValidateExpectedMethods(); err != nil {
		return fmt.Errorf("trac client validation: %w", err)
	}
	if err := client.ValidatePluginVersion(); err != nil {
		return fmt.Errorf("trac plugin version validation: %w", err)
	}

	var warnings exporter.ConversionWarnings
	client.SetConversionWarningHandler(warnings.Add)

	start := time.Now().UTC()
	index := state.ExportIndex{ExportStartedAt: start}
	var excluded []state.ExcludedPage
	if !cfg.ExportOptions.IncludeWiki { // data/wiki stays as it is, and so does what is known about it
		index.Wiki = state.LoadExportIndex(cfg.ProjectDir, cfg.ExportOptions.ExportDir).Wiki
		excluded = state.ExportWikiExcluded(cfg.ProjectDir)
	}
	if err := state.SaveExport(cfg.ProjectDir, state.Export{Status: state.StatusRunning, StartedAt: start}); err != nil {
		return err
	}
	makeMappingDir(cfg)
	steps := []struct {
		name    string
		enabled bool
		fn      func() error
	}{
		{"ticket fields", cfg.ExportOptions.IncludeTicketFields, func() error { return exporter.ExportTicketFields(client, cfg) }},
		{"tickets", true, func() (err error) {
			index.Tickets, err = exporter.ExportTickets(client, cfg)
			return err
		}},
		{"milestones", true, func() (err error) {
			index.Milestones, err = exporter.ExportMilestones(client, cfg)
			return err
		}},
		{"wiki", cfg.ExportOptions.IncludeWiki, func() (err error) {
			index.Wiki, excluded, err = exporter.ExportWiki(client, cfg)
			return err
		}},
		{"users", cfg.ExportOptions.IncludeUsers, func() error { return exporter.ExportUsers(client, cfg) }},
	}
	var enabled []string
	for _, s := range steps {
		if s.enabled {
			enabled = append(enabled, s.name)
		}
	}
	progress.pending(enabled)
	var errs []error
	for _, s := range steps {
		if !s.enabled {
			continue
		}
		progress.emit("exporting %s", s.name)
		stop := progress.track(cfg, s.name)
		err := s.fn()
		done, total := stop()
		if err != nil {
			errs = append(errs, fmt.Errorf("export %s: %w", s.name, err))
			progress.emit("export %s incomplete: %v", s.name, err)
			progress.step(Step{Name: s.name, Status: state.StatusFailed, Done: done, Total: total})
			continue
		}
		progress.emit("exported %s", s.name)
		progress.step(Step{Name: s.name, Status: state.StatusCompleted, Done: done, Total: total})
	}
	// A new export replaces the warnings of the last one, also when it is
	// incomplete: what it converted is in data/ now.
	if written, err := warnings.Write(cfg.ExportOptions.ExportDir); err != nil {
		errs = append(errs, fmt.Errorf("write conversion warnings: %w", err))
	} else {
		text, path := exporter.Summarize(written).Text, filepath.Join(cfg.ExportOptions.ExportDir, exporter.ConversionWarningsFile)
		slog.Info(text, "file", path)
		progress.emit("wrote %s: %s", path, text)
	}
	// Only a complete export knows what is gone from Trac.
	if len(errs) == 0 {
		if err := state.SaveExportIndex(cfg.ExportOptions.ExportDir, index); err != nil {
			errs = append(errs, err)
		}
	}
	exportErr := errors.Join(errs...)
	now := time.Now().UTC()
	record := state.Export{Status: state.StatusCompleted, StartedAt: start, FinishedAt: &now, WikiExcluded: excluded}
	if exportErr != nil {
		record.Status, record.Error = state.StatusFailed, exportErr.Error()
	}
	if err := state.SaveExport(cfg.ProjectDir, record); err != nil {
		return errors.Join(exportErr, err)
	}
	// After the record is saved, because it decides what counts as exported.
	logGone(cfg, progress)
	// References the import will keep are worth knowing now, but they are not
	// a fault of the export.
	if kept, err := importer.KeptReferences(cfg); err != nil {
		slog.Warn("Could not check the references in the export", "errorMsg", err)
	} else {
		for _, w := range kept {
			slog.Warn("Trac reference will be kept as text", append([]any{"detail", w.Message}, w.LogAttrs()...)...)
		}
		if len(kept) > 0 {
			progress.emit("%d Trac references cannot be resolved and stay as text", len(kept))
		}
	}
	if exportErr != nil {
		return exportErr
	}
	slog.Info("Export completed successfully", "duration", time.Since(start))
	return nil
}

// ResolveProjectID resolves gitlab.project to a numeric ID and path when
// they are not already known.
func ResolveProjectID(cfg *config.Config) error {
	if cfg.GitLab.ProjectID > 0 && cfg.GitLab.ProjectPath != "" {
		return nil
	}
	_, err := ResolveTarget(cfg)
	return err
}

// ResolveTarget looks up the configured GitLab project, stores its numeric ID
// and path in cfg, and returns its importer.TargetKey. The key is the same
// however the project is written: by ID or path, with any spelling of the URL.
func ResolveTarget(cfg *config.Config) (string, error) {
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		return "", err
	}
	project, err := client.GetTargetProject(cfg.GitLab)
	if err != nil {
		return "", err
	}
	cfg.GitLab.ProjectID = int(project.ID)
	cfg.GitLab.ProjectPath = project.PathWithNamespace
	return importer.TargetKey(project), nil
}

// Migrate runs the enabled import phases and records each one in
// state/migration.yaml. cfg.DryRun selects preview vs writing to GitLab.
// It returns the final state; ErrPhaseFailures means the run finished with
// failed phases or objects.
func Migrate(cfg *config.Config, progress *Progress) (*state.Migration, error) {
	if err := ResolveProjectID(cfg); err != nil {
		return nil, fmt.Errorf("resolve GitLab project: %w", err)
	}
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		return nil, err
	}
	if err := client.ValidateGitLab(); err != nil {
		return nil, fmt.Errorf("GitLab validation failed: %w", err)
	}
	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return nil, err
	}
	target := state.Target{Key: importer.TargetKey(project), URL: cfg.GitLab.BaseURL, ID: int(project.ID), Path: project.PathWithNamespace}
	// Before anything is written: never overwrite content that is not ours.
	existing, err := client.ListProjectIssues(cfg.GitLab.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("list target issues: %w", err)
	}
	present, err := importer.CheckTarget(client, cfg, cfg.GitLab.ProjectID, existing)
	if err != nil {
		return nil, err
	}
	if present == 0 && !cfg.DryRun {
		if err := importer.RetireUntaggedRecords(cfg); err != nil {
			return nil, err
		}
	}
	if cfg.ImportOptions.ImportMilestones && !cfg.DryRun {
		if err := importer.StartMilestoneRecords(client, cfg, cfg.GitLab.ProjectID, present); err != nil {
			return nil, err
		}
	}

	statePath := filepath.Join(cfg.ProjectDir, "state", "migration.yaml")
	saved, err := state.Load(statePath)
	if err != nil {
		return nil, err
	}
	// A dry-run keeps the last real run alongside it; a real run continues
	// only from the last real run, and only when that wrote to the same target.
	if last := saved.LastExecuteRun(); !cfg.DryRun && last != nil && !last.RanOn(target) {
		saved = &state.Migration{Status: state.StatusPending}
	}
	run := state.Begin(saved, cfg.DryRun)
	if !cfg.DryRun {
		run.Target, run.ExportStartedAt = &target, state.ExportStartedAt(cfg.ProjectDir)
	}
	run.Status = state.StatusRunning
	if err := run.Save(statePath); err != nil {
		return nil, err
	}
	if cfg.DryRun {
		slog.Info("Running in dry-run mode; pass --execute to write to GitLab")
	}

	logGone(cfg, progress)

	phases := []struct {
		name    string
		enabled bool
		fn      func() (importer.Result, error)
	}{
		{"milestones", cfg.ImportOptions.ImportMilestones, func() (importer.Result, error) { return importer.ImportMilestones(client, cfg) }},
		{"issues", cfg.ImportOptions.ImportIssues, func() (importer.Result, error) { return importer.ImportIssues(client, cfg) }},
		{"notes", cfg.ImportOptions.ImportNotes, func() (importer.Result, error) { return importer.ImportNotes(client, cfg) }},
		{"attachments", cfg.ImportOptions.ImportAttachments, func() (importer.Result, error) { return importer.ImportAttachments(client, cfg) }},
		{"wiki", cfg.ImportOptions.ImportWiki, func() (importer.Result, error) { return importer.ImportWiki(client, cfg) }},
	}
	var enabled []string
	for _, p := range phases {
		if p.enabled {
			enabled = append(enabled, p.name)
		}
	}
	progress.pending(enabled)
	failed := false
	for _, p := range phases {
		if !p.enabled {
			continue
		}
		progress.emit("phase %s", p.name)
		run.StartPhase(p.name)
		if err := run.Save(statePath); err != nil {
			return run, err
		}
		stop := progress.track(cfg, p.name)
		result, err := p.fn()
		_, _ = stop()
		if err != nil && result.Failed == 0 { // the phase stopped, so it did not complete
			result.Failed = 1
			result.Errors = append(result.Errors, err.Error())
		}
		run.FinishPhase(p.name, result.Total, result.Completed, result.Failed, result.Skipped, result.SkipReason, result.Errors)
		progress.step(Step{Name: p.name, Status: run.Phases[p.name].Status, Done: result.Completed, Total: result.Total, Failed: result.Failed, Skipped: result.Skipped, SkipReason: result.SkipReason})
		switch {
		case err != nil:
			failed = true
			slog.Error("Phase failed", "phase", p.name, "errorMsg", err)
			progress.emit("phase %s failed: %v", p.name, err)
		case result.Failed > 0:
			failed = true
			slog.Warn("Phase completed with errors", "phase", p.name, "failed", result.Failed)
		}
		if result.Skipped > 0 {
			slog.Warn("Phase skipped content", "phase", p.name, "skipped", result.Skipped, "reason", result.SkipReason)
		}
		if err := run.Save(statePath); err != nil {
			return run, err
		}
		progress.emit("phase %s: %d/%d completed, %d failed, %d skipped", p.name, result.Completed, result.Total, result.Failed, result.Skipped)
		if result.SkipReason != "" {
			progress.emit("%s", result.SkipReason)
		}
	}

	run.Finish(failed)
	if err := run.Save(statePath); err != nil {
		return run, err
	}
	if failed {
		return run, ErrPhaseFailures
	}
	return run, nil
}
