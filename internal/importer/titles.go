package importer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/references"
	"github.com/bnidev/trac2gitlab/internal/utils"
)

// maxTitle is the longest issue title GitLab accepts, in characters.
const maxTitle = 255

func issueTitle(refs *references.Refs, summary string) string {
	return strings.TrimSpace(refs.RewriteTitle(summary))
}

// shortTitle cuts a title GitLab would refuse. The caller keeps the full one.
func shortTitle(title string) string {
	runes := []rune(title)
	if len(runes) <= maxTitle {
		return title
	}
	return strings.TrimSpace(string(runes[:maxTitle-1])) + "…"
}

// LongTitles returns the exported tickets whose title has to be shortened.
func LongTitles(cfg *config.Config) ([]int, error) {
	refs, err := LoadReferences(cfg)
	if err != nil {
		return nil, err
	}
	files, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return nil, fmt.Errorf("read tickets: %w", err)
	}
	var ids []int
	for _, data := range files {
		var ticket IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			return nil, fmt.Errorf("parse ticket: %w", err)
		}
		if title := issueTitle(refs, ticket.Attributes.Summary); shortTitle(title) != title {
			ids = append(ids, ticket.ID)
		}
	}
	return ids, nil
}
