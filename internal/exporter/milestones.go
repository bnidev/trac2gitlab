package exporter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// ExportMilestones exports milestones from Trac and saves them as JSON files.
// It returns the names of all milestones in Trac.
func ExportMilestones(client *trac.Client, config *config.Config) ([]string, error) {
	slog.Info("Starting milestone export...")

	milestoneNames, err := client.GetMilestoneNames()
	if err != nil {
		return nil, fmt.Errorf("failed to get milestone names: %w", err)
	}

	milestonesDir := filepath.Join(config.ExportOptions.ExportDir, "milestones")
	if err := os.MkdirAll(milestonesDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create milestones directory: %w", err)
	}

	slog.Debug("Milestones found", "count", len(milestoneNames))

	var failed failures
	// Before anything is written, so that no milestone replaces the file of another.
	for _, name := range milestoneNames {
		if err := moveOldMilestoneFile(milestonesDir, name); err != nil {
			failed.add("milestone %q: %v", name, err)
		}
	}

	names := make([]string, 0, len(milestoneNames))
	for i, name := range milestoneNames {
		config.ReportProgress(i, len(milestoneNames))
		milestone, err := client.GetMilestoneByName(name)
		if err != nil {
			failed.add("milestone %q: %v", name, err)
			continue
		}
		names = append(names, milestone.Name)

		filename := filepath.Join(milestonesDir, milestoneFileName(name))
		file, err := os.Create(filename)
		if err != nil {
			failed.add("milestone %q: %v", name, err)
			continue
		}

		encoder := json.NewEncoder(file)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(milestone); err != nil {
			failed.add("milestone %q: %v", name, err)
		}

		if cerr := file.Close(); cerr != nil {
			failed.add("milestone %q: %v", name, cerr)
		}
	}

	config.ReportProgress(len(milestoneNames), len(milestoneNames))
	slog.Info("Milestone export finished", "count", len(milestoneNames))
	return names, failed.err()
}

// milestoneFileName keeps a milestone title inside the milestones directory.
// Titles like "Project Matrix CR 11/2026" must not create a subpath, and no two
// titles may share a file, so "%" is escaped too. The title is read back from the
// JSON body, so the filename is only a container.
func milestoneFileName(name string) string {
	return "milestone-" + strings.NewReplacer("%", "%25", "/", "%2F").Replace(name) + ".json"
}

// moveOldMilestoneFile renames the file of an older version, which wrote "/" as
// "-" and kept "%". Left behind, the milestone would be imported twice.
func moveOldMilestoneFile(dir, name string) error {
	oldPath := filepath.Join(dir, "milestone-"+strings.ReplaceAll(name, "/", "-")+".json")
	newPath := filepath.Join(dir, milestoneFileName(name))
	if oldPath == newPath {
		return nil
	}
	data, err := os.ReadFile(oldPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Another milestone can own the file. A file cut off by an interrupted export
	// is moved, because the import cannot read it and this export replaces it.
	var old struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &old) == nil && old.Name != name {
		return nil
	}
	return os.Rename(oldPath, newPath)
}
