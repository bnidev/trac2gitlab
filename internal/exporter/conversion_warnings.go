package exporter

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// ConversionWarningsFile is the file in the export dir that lists the Trac
// markup the export could not convert exactly.
const ConversionWarningsFile = "conversion-warnings.json"

type conversionWarningsFile struct {
	Warnings []trac.ConversionWarning `json:"warnings"`
}

// ConversionWarnings collects conversion warnings during an export. Add is
// safe for concurrent use.
type ConversionWarnings struct {
	mu   sync.Mutex
	list []trac.ConversionWarning
}

// Add records one warning.
func (c *ConversionWarnings) Add(w trac.ConversionWarning) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.list = append(c.list, w)
}

// Write replaces the conversion warnings file in exportDir with the collected
// warnings, sorted by ticket and wiki page and without repeats, and returns
// what it wrote. No warnings write an empty list.
func (c *ConversionWarnings) Write(exportDir string) ([]trac.ConversionWarning, error) {
	c.mu.Lock()
	list := slices.Clone(c.list)
	c.mu.Unlock()
	if list == nil {
		list = []trac.ConversionWarning{}
	}
	slices.SortStableFunc(list, compareWarnings)
	// The users step fetches every ticket a second time, which repeats its
	// warnings; an identical record is the same warning.
	list = slices.Compact(list)

	data, err := json.MarshalIndent(conversionWarningsFile{Warnings: list}, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(exportDir, ConversionWarningsFile)
	if err := os.WriteFile(path+".tmp", append(data, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", ConversionWarningsFile, err)
	}
	return list, os.Rename(path+".tmp", path)
}

// LoadConversionWarnings reads the conversion warnings file in exportDir.
// found is false when there is no file, e.g. before the first export.
func LoadConversionWarnings(exportDir string) (warnings []trac.ConversionWarning, found bool, err error) {
	data, err := os.ReadFile(filepath.Join(exportDir, ConversionWarningsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var file conversionWarningsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, true, fmt.Errorf("%s does not parse: %w", ConversionWarningsFile, err)
	}
	if file.Warnings == nil {
		file.Warnings = []trac.ConversionWarning{}
	}
	return file.Warnings, true, nil
}

// fieldOrder puts a ticket's description before its comments.
var fieldOrder = map[string]int{trac.FieldDescription: 0, trac.FieldComment: 1}

func compareWarnings(a, b trac.ConversionWarning) int {
	commentA, _ := strconv.Atoi(a.Comment)
	commentB, _ := strconv.Atoi(b.Comment)
	return cmp.Or(
		cmp.Compare(a.Page, b.Page), // tickets have no page, so they come first
		cmp.Compare(a.Ticket, b.Ticket),
		cmp.Compare(fieldOrder[a.Field], fieldOrder[b.Field]),
		cmp.Compare(commentA, commentB),
		cmp.Compare(a.Comment, b.Comment),
		cmp.Compare(a.Version, b.Version),
		cmp.Compare(a.Message, b.Message),
	)
}

// WarningGroup is the conversion warnings of one ticket or wiki page.
type WarningGroup struct {
	Object string        `json:"object"` // "ticket #12" or "wiki page Start"
	Items  []WarningItem `json:"items"`
}

// WarningItem is one message within a ticket or page. A message repeated in
// several versions of a wiki page is listed once, with its versions.
type WarningItem struct {
	Where    string  `json:"where"` // "description", "comment 3", "page"
	Message  string  `json:"message"`
	Versions []int64 `json:"versions,omitempty"`
	// VersionText names the versions, e.g. "versions 1–3, 5".
	VersionText string `json:"versionText,omitempty"`
}

// ConversionSummary counts conversion warnings for display.
type ConversionSummary struct {
	// Text says how many warnings there are, e.g. "12 conversion warnings
	// in 5 tickets and 2 wiki pages".
	Text      string         `json:"text"`
	Warnings  int            `json:"warnings"`
	Tickets   int            `json:"tickets"`
	WikiPages int            `json:"wikiPages"`
	Groups    []WarningGroup `json:"groups"`
}

func (s ConversionSummary) describe() string {
	if s.Warnings == 0 {
		return "No conversion warnings"
	}
	var in []string
	if s.Tickets > 0 {
		in = append(in, plural(s.Tickets, "ticket"))
	}
	if s.WikiPages > 0 {
		in = append(in, plural(s.WikiPages, "wiki page"))
	}
	return plural(s.Warnings, "conversion warning") + " in " + strings.Join(in, " and ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Summarize groups conversion warnings by ticket and wiki page, in the order
// of the file.
func Summarize(warnings []trac.ConversionWarning) ConversionSummary {
	s := ConversionSummary{Warnings: len(warnings), Groups: []WarningGroup{}}
	index := map[string]int{} // object -> group
	items := map[string]int{} // object, where, message -> item
	for _, w := range warnings {
		object, where := fmt.Sprintf("ticket #%d", w.Ticket), w.Field
		if w.Page != "" {
			object = "wiki page " + w.Page
		}
		if w.Field == trac.FieldComment && w.Comment != "" {
			where += " " + w.Comment
		}
		g, ok := index[object]
		if !ok {
			g = len(s.Groups)
			index[object] = g
			s.Groups = append(s.Groups, WarningGroup{Object: object})
			if w.Page != "" {
				s.WikiPages++
			} else {
				s.Tickets++
			}
		}
		key := object + "\x00" + where + "\x00" + w.Message
		if i, ok := items[key]; ok {
			if w.Version != 0 {
				item := &s.Groups[g].Items[i]
				item.Versions = append(item.Versions, w.Version)
			}
			continue
		}
		item := WarningItem{Where: where, Message: w.Message}
		if w.Version != 0 {
			item.Versions = []int64{w.Version}
		}
		items[key] = len(s.Groups[g].Items)
		s.Groups[g].Items = append(s.Groups[g].Items, item)
	}
	for g := range s.Groups {
		for i := range s.Groups[g].Items {
			item := &s.Groups[g].Items[i]
			item.VersionText = versionText(item.Versions)
		}
	}
	s.Text = s.describe()
	return s
}

func versionText(versions []int64) string {
	if len(versions) == 0 {
		return ""
	}
	var parts []string
	for start := 0; start < len(versions); {
		end := start
		for end+1 < len(versions) && versions[end+1] == versions[end]+1 {
			end++
		}
		if end > start {
			parts = append(parts, fmt.Sprintf("%d–%d", versions[start], versions[end]))
		} else {
			parts = append(parts, strconv.FormatInt(versions[start], 10))
		}
		start = end + 1
	}
	word := "versions "
	if len(versions) == 1 {
		word = "version "
	}
	return word + strings.Join(parts, ", ")
}
