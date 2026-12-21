package exporter

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestConversionWarningsWriteReplacesFile(t *testing.T) {
	dir := t.TempDir()

	var first ConversionWarnings
	first.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: "old"})
	if _, err := first.Write(dir); err != nil {
		t.Fatal(err)
	}

	var second ConversionWarnings
	second.Add(trac.ConversionWarning{Page: "Start", Version: 1, Field: trac.FieldPage, Message: "new"})
	if _, err := second.Write(dir); err != nil {
		t.Fatal(err)
	}

	got, found, err := LoadConversionWarnings(dir)
	if err != nil || !found {
		t.Fatalf("load: found=%v err=%v", found, err)
	}
	want := []trac.ConversionWarning{{Page: "Start", Version: 1, Field: trac.FieldPage, Message: "new"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rerun must replace the file:\n got %+v\nwant %+v", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, ConversionWarningsFile+".tmp")); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind: %v", err)
	}
}

func TestConversionWarningsWriteNoneIsEmptyList(t *testing.T) {
	dir := t.TempDir()
	var none ConversionWarnings
	if _, err := none.Write(dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ConversionWarningsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"warnings": []`) {
		t.Errorf("no warnings must write an empty list, got %s", raw)
	}
	got, found, err := LoadConversionWarnings(dir)
	if err != nil || !found || got == nil || len(got) != 0 {
		t.Errorf("load = %v, %v, %v; want empty, found", got, found, err)
	}
}

func TestLoadConversionWarningsMissing(t *testing.T) {
	got, found, err := LoadConversionWarnings(t.TempDir())
	if err != nil || found || got != nil {
		t.Errorf("missing file = %v, %v, %v; want nil, not found, no error", got, found, err)
	}
}

func TestConversionWarningsWriteSortsAndDropsRepeats(t *testing.T) {
	var c ConversionWarnings
	in := []trac.ConversionWarning{
		{Page: "B", Version: 2, Field: trac.FieldPage, Message: "m"},
		{Ticket: 10, Field: trac.FieldComment, Comment: "10", Message: "m"},
		{Ticket: 10, Field: trac.FieldComment, Comment: "2", Message: "m"},
		{Ticket: 10, Field: trac.FieldDescription, Message: "m"},
		{Page: "A", Version: 1, Field: trac.FieldPage, Message: "m"},
		{Ticket: 2, Field: trac.FieldDescription, Message: "m"},
		{Ticket: 10, Field: trac.FieldDescription, Message: "m"}, // fetched again by the users step
	}
	var wg sync.WaitGroup
	for _, w := range in {
		wg.Add(1)
		go func() { defer wg.Done(); c.Add(w) }()
	}
	wg.Wait()

	got, err := c.Write(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := []trac.ConversionWarning{
		{Ticket: 2, Field: trac.FieldDescription, Message: "m"},
		{Ticket: 10, Field: trac.FieldDescription, Message: "m"},
		{Ticket: 10, Field: trac.FieldComment, Comment: "2", Message: "m"},
		{Ticket: 10, Field: trac.FieldComment, Comment: "10", Message: "m"},
		{Page: "A", Version: 1, Field: trac.FieldPage, Message: "m"},
		{Page: "B", Version: 2, Field: trac.FieldPage, Message: "m"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order:\n got %+v\nwant %+v", got, want)
	}
}

func TestSummarize(t *testing.T) {
	tests := []struct {
		name     string
		in       []trac.ConversionWarning
		text     string
		tickets  int
		pages    int
		objects  []string
		firstOut WarningItem
	}{
		{
			name: "none",
			text: "No conversion warnings",
		},
		{
			name:     "one ticket",
			in:       []trac.ConversionWarning{{Ticket: 7, Field: trac.FieldComment, Comment: "3", Message: "m"}},
			text:     "1 conversion warning in 1 ticket",
			tickets:  1,
			objects:  []string{"ticket #7"},
			firstOut: WarningItem{Where: "comment 3", Message: "m"},
		},
		{
			name: "tickets and pages, versions merged",
			in: []trac.ConversionWarning{
				{Ticket: 1, Field: trac.FieldDescription, Message: "a"},
				{Ticket: 1, Field: trac.FieldDescription, Message: "b"},
				{Ticket: 2, Field: trac.FieldDescription, Message: "a"},
				{Page: "Start", Version: 1, Field: trac.FieldPage, Message: "x"},
				{Page: "Start", Version: 2, Field: trac.FieldPage, Message: "x"},
				{Page: "Start", Version: 3, Field: trac.FieldPage, Message: "x"},
				{Page: "Start", Version: 5, Field: trac.FieldPage, Message: "x"},
			},
			text:     "7 conversion warnings in 2 tickets and 1 wiki page",
			tickets:  2,
			pages:    1,
			objects:  []string{"ticket #1", "ticket #2", "wiki page Start"},
			firstOut: WarningItem{Where: "description", Message: "a"},
		},
		{
			name:     "pages only",
			in:       []trac.ConversionWarning{{Page: "A", Version: 4, Field: trac.FieldPage, Message: "x"}, {Page: "B", Version: 1, Field: trac.FieldPage, Message: "x"}},
			text:     "2 conversion warnings in 2 wiki pages",
			pages:    2,
			objects:  []string{"wiki page A", "wiki page B"},
			firstOut: WarningItem{Where: "page", Message: "x", Versions: []int64{4}, VersionText: "version 4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Summarize(tt.in)
			if s.Text != tt.text || s.Tickets != tt.tickets || s.WikiPages != tt.pages || s.Warnings != len(tt.in) {
				t.Errorf("summary = %q %d tickets %d pages %d warnings", s.Text, s.Tickets, s.WikiPages, s.Warnings)
			}
			var objects []string
			for _, g := range s.Groups {
				objects = append(objects, g.Object)
			}
			if !reflect.DeepEqual(objects, tt.objects) {
				t.Errorf("objects = %v, want %v", objects, tt.objects)
			}
			if len(s.Groups) > 0 && !reflect.DeepEqual(s.Groups[0].Items[0], tt.firstOut) {
				t.Errorf("first item = %+v, want %+v", s.Groups[0].Items[0], tt.firstOut)
			}
		})
	}
}

func TestSummarizeMergesVersions(t *testing.T) {
	s := Summarize([]trac.ConversionWarning{
		{Page: "Start", Version: 1, Field: trac.FieldPage, Message: "x"},
		{Page: "Start", Version: 2, Field: trac.FieldPage, Message: "x"},
		{Page: "Start", Version: 3, Field: trac.FieldPage, Message: "x"},
		{Page: "Start", Version: 5, Field: trac.FieldPage, Message: "x"},
		{Page: "Start", Version: 5, Field: trac.FieldPage, Message: "y"},
	})
	items := s.Groups[0].Items
	if len(items) != 2 || items[0].VersionText != "versions 1–3, 5" || items[1].VersionText != "version 5" {
		t.Errorf("items = %+v", items)
	}
}
