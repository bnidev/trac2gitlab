package exporter

import (
	"encoding/json"
	"fmt"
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
	names := make([]string, 0, len(milestoneNames))
	for i, name := range milestoneNames {
		config.ReportProgress(i, len(milestoneNames))
		milestone, err := client.GetMilestoneByName(name)
		if err != nil {
			failed.add("milestone %q: %v", name, err)
			continue
		}
		names = append(names, milestone.Name)

		filename := filepath.Join(milestonesDir, fmt.Sprintf("milestone-%s.json", milestoneFileName(name)))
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
// Titles like "Project Matrix CR 11/2026" must not create a subpath; the title
// is read back from the JSON body, so the filename is only a container.
func milestoneFileName(name string) string {
	return strings.ReplaceAll(name, "/", "-")
}
