package importer

import (
	"regexp"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

var quickActionLine = regexp.MustCompile(`(?m)^([ \t]*)/([A-Za-z])`)

// escapeQuickActions keeps GitLab from running old text as commands: a line
// like "/close" in a note or description would close the issue and vanish. The
// backslash is a Markdown escape, so the text still reads "/close". GitLab
// ignores commands inside fenced code, where the backslash would be visible.
func escapeQuickActions(text string) string {
	return utils.OutsideCode(text, func(s string) string {
		return quickActionLine.ReplaceAllString(s, `$1\/$2`)
	})
}
