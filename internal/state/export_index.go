package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// ExportIndexFile is the file in the export dir that lists what the last
// complete export found in Trac.
const ExportIndexFile = "export-index.json"

// ExportIndex lists what a complete export found in Trac, so files of an older
// export can be told apart. It is next to those files and not in
// state/export.yaml: it is long, and it must not outlive or miss them. A nil
// list was not asked for; an empty one means that Trac returned nothing.
type ExportIndex struct {
	// ExportStartedAt names the export in state/export.yaml it belongs to.
	ExportStartedAt time.Time `json:"export_started_at"`
	Tickets         []int     `json:"tickets"`
	Milestones      []string  `json:"milestones"`
	// Wiki has the latest version of each page, without the excluded pages:
	// those are in state/export.yaml.
	Wiki map[string]int64 `json:"wiki"`
}

// SaveExportIndex writes the index into exportDir.
func SaveExportIndex(exportDir string, index ExportIndex) error {
	data, err := json.Marshal(index)
	if err != nil {
		return fmt.Errorf("encode export index: %w", err)
	}
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		return fmt.Errorf("create export directory: %w", err)
	}
	path := filepath.Join(exportDir, ExportIndexFile)
	if err := os.WriteFile(path+".tmp", append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write export index: %w", err)
	}
	return os.Rename(path+".tmp", path)
}

// LoadExportIndex returns the index of the last export. It is empty, which says
// nothing about what is in Trac, unless that export was complete and wrote it:
// a failed or interrupted export, one of an older version, and a file that
// cannot be read never make content count as gone.
func LoadExportIndex(projectDir, exportDir string) ExportIndex {
	var export Export
	data, err := os.ReadFile(exportPath(projectDir))
	if err != nil || yaml.Unmarshal(data, &export) != nil || export.Status != StatusCompleted {
		return ExportIndex{}
	}
	var index ExportIndex
	data, err = os.ReadFile(filepath.Join(exportDir, ExportIndexFile))
	if err != nil || json.Unmarshal(data, &index) != nil ||
		index.ExportStartedAt.IsZero() || !index.ExportStartedAt.Equal(export.StartedAt) {
		return ExportIndex{}
	}
	return index
}
