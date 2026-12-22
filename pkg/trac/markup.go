package trac

import (
	"log/slog"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

// Fields a ConversionWarning can name.
const (
	FieldDescription = "description"
	FieldComment     = "comment"
	FieldPage        = "page"
)

// ConversionWarning is Trac markup that could not be converted to Markdown
// exactly. Ticket or Page names the object, Field the text within it.
type ConversionWarning struct {
	Ticket  int64  `json:"ticket,omitempty"`
	Page    string `json:"page,omitempty"`
	Version int64  `json:"version,omitempty"`
	Field   string `json:"field"`
	Comment string `json:"comment,omitempty"`
	Message string `json:"message"`
}

// SetConversionWarningHandler makes the client pass every conversion warning
// of imported text (ticket descriptions, comments, wiki pages) to fn. fn may
// be called from several goroutines at once.
func (c *Client) SetConversionWarningHandler(fn func(ConversionWarning)) {
	c.onWarning = fn
}

// toMarkdown converts Trac wiki text to Markdown and logs what could not be
// converted exactly. where names the text; with report set, the warnings also
// go to the conversion warning handler.
func (c *Client) toMarkdown(text string, where ConversionWarning, report bool) string {
	out, warnings := utils.ConvertTracToMarkdown(text)
	for _, msg := range warnings {
		slog.Warn("Trac markup kept or changed during conversion", append([]any{"detail", msg}, where.LogAttrs()...)...)
		if report && c.onWarning != nil {
			w := where
			w.Message = msg
			c.onWarning(w)
		}
	}
	return out
}

// LogAttrs names the text as slog key/value pairs, leaving out empty parts.
func (w ConversionWarning) LogAttrs() []any {
	var attrs []any
	if w.Ticket != 0 {
		attrs = append(attrs, "ticket", w.Ticket)
	}
	if w.Page != "" {
		attrs = append(attrs, "page", w.Page)
	}
	if w.Version != 0 {
		attrs = append(attrs, "version", w.Version)
	}
	attrs = append(attrs, "field", w.Field)
	if w.Comment != "" {
		attrs = append(attrs, "comment", w.Comment)
	}
	return attrs
}
