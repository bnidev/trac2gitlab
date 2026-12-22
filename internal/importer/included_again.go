package importer

import (
	"fmt"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/internal/utils"
)

// IncludedAgainText names the wiki pages that the last export left out but the
// current rules include, or returns "" for none. data/ has no current copy of
// such a page: its files are from an older export, or there are none. The rules
// see the author that Trac had, so a new export always settles it.
func IncludedAgainText(cfg *config.Config) string {
	var names []string
	for _, page := range state.ExportWikiExcluded(cfg.ProjectDir) {
		if !cfg.ExportOptions.WikiExcluded(page.Name, page.Author) {
			names = append(names, page.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("The last export left out wiki pages that are no longer excluded (%d): %s. data/ has an old copy of them or none, and their conversion warnings are missing; run the export again", len(names), utils.FirstTen(names))
}
