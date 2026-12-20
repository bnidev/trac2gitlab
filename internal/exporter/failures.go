package exporter

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
)

// failures collects what could not be exported. An export goes on after a
// failed object, but must not end as a success: the missing object would be
// absent from the import and from validation alike.
type failures struct {
	mu   sync.Mutex
	msgs []string
}

func (f *failures) add(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	slog.Error("Export failed for one object", "errorMsg", msg)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, msg)
}

func (f *failures) err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.msgs) == 0 {
		return nil
	}
	sort.Strings(f.msgs)
	shown, more := f.msgs, ""
	if len(shown) > 5 {
		more = fmt.Sprintf("; and %d more", len(shown)-5)
		shown = shown[:5]
	}
	return fmt.Errorf("%d not exported: %s%s", len(f.msgs), strings.Join(shown, "; "), more)
}
