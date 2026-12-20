package trac

import (
	"log/slog"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

// toMarkdown converts Trac wiki text to Markdown and logs what could not be
// converted exactly. where names the text, as slog key/value pairs.
func toMarkdown(text string, where ...any) string {
	out, warnings := utils.ConvertTracToMarkdown(text)
	for _, warning := range warnings {
		slog.Warn("Trac markup kept or changed during conversion", append([]any{"detail", warning}, where...)...)
	}
	return out
}
