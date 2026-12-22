package importer

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

const (
	noTicketFile = " kept: it matches no uploaded attachment of this ticket"
	noPageFile   = " kept: it matches no uploaded attachment of this page"
)

// keptFixture exports ticket 1 (attachment own.png, one comment) and the wiki
// page Page (attachment shot.png) with the given Trac text.
func keptFixture(t *testing.T, description, comment, page string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{ProjectDir: dir}
	cfg.ExportOptions.ExportDir = filepath.Join(dir, "data")
	cfg.ImportOptions.ImportAttachments = true
	cfg.References = config.ReferenceOptions{
		Enabled:        true,
		TicketsFile:    filepath.Join(dir, "tickets.json"),
		ChangesetsFile: filepath.Join(dir, "changesets.json"),
	}
	writeKeptTicket(t, cfg, description, comment)
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Page.v3.json"),
		`{"name":"Page","author":"ann","version":3,"attachments":[{"Filename":"shot.png"}]}`)
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "wiki", "Page.v3.md"), utils.TracToMarkdown(page))
	return cfg
}

func writeKeptTicket(t *testing.T, cfg *config.Config, description, comment string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"ID": 1, "TimeCreated": "2020-01-02T03:04:05Z", "TimeChanged": "2020-01-02T03:04:05Z",
		"Attributes":  map[string]any{"summary": "T", "description": utils.TracToMarkdown(description)},
		"Attachments": []any{map[string]any{"Filename": "own.png"}},
		"Comments": []any{map[string]any{
			"Time": "2020-01-03T00:00:00Z", "Author": "ann", "Field": "comment", "OldValue": "1.2",
			"NewValue": utils.TracToMarkdown(comment),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(cfg.ExportOptions.ExportDir, "tickets", "ticket-1.json"), string(data))
}

func keptMessages(t *testing.T, cfg *config.Config) []string {
	t.Helper()
	kept, err := KeptReferences(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, w := range kept {
		messages = append(messages, w.Message)
	}
	return messages
}

func TestKeptReferencesNamesTheObject(t *testing.T) {
	cfg := keptFixture(t, "[[Image(own.png)]] [[Image(other.png)]]", "[[Image(own.png)]] attachment:shot.png", "[[Image(shot.png)]] [[Image(own.png)]]")
	want := []trac.ConversionWarning{
		{Ticket: 1, Field: trac.FieldDescription, Message: "[[Image(other.png)]]" + noTicketFile},
		{Ticket: 1, Field: trac.FieldComment, Comment: "2", Message: "attachment:shot.png" + noTicketFile},
		{Page: "Page", Version: 3, Field: trac.FieldPage, Message: "[[Image(own.png)]]" + noPageFile},
	}
	got, err := KeptReferences(cfg)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v\n got %+v\nwant %+v", err, got, want)
	}

	cfg.ExportOptions.WikiExclude = []string{"Page"} // not imported, so nothing to check there
	if got, err := KeptReferences(cfg); err != nil || !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("excluded page: %v, %+v", err, got)
	}
}

func TestKeptReferencesInText(t *testing.T) {
	const (
		noCommit = " kept: no commit for it in the changeset mapping"
		noTicket = " kept: not in the ticket mapping"
		noPage   = " kept: no imported wiki page with that name"
		several  = " kept: it names several tickets, and only single tickets become links"
		changed  = " kept: it names several tickets, and the ticket mapping changes the number of at least one"
		notPlain = " kept: it is not a plain ticket number"
		prefix   = " kept: it has a prefix, like a link to another Trac (InterTrac)"
	)
	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"plain text":           {in: "see attachment: none, ticket: none"},
		"own image":            {in: "[[Image(own.png, 400px)]]"},
		"own attachment":       {in: `attachment:"own.png"`},
		"other ticket's image": {in: "[[Image(ticket:2:x.png, 50%)]]", want: []string{"[[Image(ticket:2:x.png, 50%)]]" + noTicketFile}},
		"image in table":       {in: "||a||[[Image(x.png)]]||", want: []string{"[[Image(x.png)]]" + noTicketFile}},
		"missing attachment":   {in: `see attachment:"x y.png".`, want: []string{`attachment:"x y.png"` + noTicketFile}},
		"attachment elsewhere": {in: `attachment:"x.png":ticket:2`, want: []string{`attachment:"x.png":ticket:2` + noTicketFile}},
		"unquoted attachment":  {in: "[attachment:own.png label] attachment:own.png."},
		"attachment link":      {in: "[[attachment:own.png]] [[attachment:x.png|label]]", want: []string{"attachment:x.png" + noTicketFile}},
		"other ticket's file":  {in: "attachment:own.png:ticket:9", want: []string{"attachment:own.png:ticket:9" + noTicketFile}},
		"other page's file":    {in: "attachment:own.png:wiki:Page", want: []string{"attachment:own.png:wiki:Page" + noTicketFile}},
		"inline code":          {in: "`[[Image(x.png)]]` {{{attachment:x.png}}}"},
		"code block":           {in: "{{{\n[[Image(x.png)]]\nticket:9\n}}}"},
		"escaped":              {in: "![[Image(x.png)]] !ticket:9"},
		"inside other macro":   {in: "[[Include(wiki:Gone)]]"},
		"inside url":           {in: "http://trac/x?attachment:y.png [http://trac/ticket:9 label]"},
		"repeated":             {in: "[[Image(x.png)]] [[Image(x.png)]]", want: []string{"[[Image(x.png)]]" + noTicketFile}},
		"known ticket":         {in: "ticket:5 #9"},
		"unknown ticket":       {in: "ticket:9", want: []string{"ticket:9" + noTicket}},
		"known ticket comment": {in: "ticket:5#comment:1 [ticket:5#comment:1 a] [[ticket:5#comment:1|a]] #5#comment:1 ticket:5#a [ticket:5?a=1 b]"},
		"unknown comment":      {in: "see ticket:9#comment:1.", want: []string{"ticket:9#comment:1" + noTicket}},
		"unknown comment link": {in: "[ticket:9#comment:1 a]", want: []string{"ticket:9#comment:1" + noTicket}},
		"unknown comment [[]]": {in: "[[ticket:9#comment:1|a]]", want: []string{"ticket:9#comment:1" + noTicket}},
		"unknown short form":   {in: "(#9#comment:1)", want: []string{"#9#comment:1" + noTicket}},
		"unknown query":        {in: "[ticket:9?a=(1),2 b]", want: []string{"ticket:9?a=(1),2" + noTicket}},
		"ticket range":         {in: "see ticket:5-7.", want: []string{"ticket:5-7" + several}},
		"ticket list":          {in: "(ticket:5,9), ticket:#5,6", want: []string{"ticket:#5,6" + several, "ticket:5,9" + several}},
		"range and list":       {in: "ticket:5-7,12,", want: []string{"ticket:5-7,12" + several}},
		"unknown range":        {in: "ticket:100-300", want: []string{"ticket:100-300" + several}},
		"range with query":     {in: "ticket:5-7?a=1", want: []string{"ticket:5-7?a=1" + several}},
		"range link":           {in: "[ticket:5,6 a] [[ticket:5-7|a]]", want: []string{"ticket:5,6" + several, "ticket:5-7" + several}},
		"range of a comment":   {in: "comment:1:ticket:5-7", want: []string{"comment:1:ticket:5-7" + several}},
		"range then tickets":   {in: "ticket:5-7,ticket:5,ticket:9", want: []string{"ticket:5-7" + several, "ticket:9" + noTicket}},
		"no range":             {in: "ticket:5, and ticket:5,ticket:5 ticket:5-based ticket:5 - 7 ticket:5: comment:1:ticket:5 #5-7 #5,6"},
		"escaped range":        {in: "!ticket:5-7 ![ticket:5,6 a] `ticket:5-7`"},
		"changed short range":  {in: "(#1-3), PR #1-2020 &#1-3", want: []string{"#1-2020" + changed, "#1-3" + changed}},
		"changed short list":   {in: "#3,1. #1,#5", want: []string{"#3,1" + changed}},
		"changed inside range": {in: "#5-7,0-2 ticket:#1-3", want: []string{"#5-7,0-2" + changed, "ticket:#1-3" + several}},
		"unchanged short list": {in: "#5-7 #2,5 #2-9 #5#comment:1"},
		"escaped short list":   {in: "!#1-3 `#1,3` [[M(#1-3)]] https://h/#1-3"},
		"file after a ticket":  {in: "ticket:5:a.png, [ticket:5:b.png a] ticket:5b", want: []string{"ticket:5:a.png" + notPlain, "ticket:5:b.png" + notPlain, "ticket:5b" + notPlain}},
		"escaped comment":      {in: "!ticket:9#comment:1 !#9#comment:1 ![ticket:9#comment:1 a] `ticket:9#comment:1`"},
		"known changeset":      {in: "changeset:abcdef12"},
		"unknown changeset":    {in: "In [changeset:123456789].", want: []string{"changeset:123456789" + noCommit}},
		"known page":           {in: "wiki:Page [wiki:Page label]"},
		"unknown page":         {in: "wiki:Gone", want: []string{"wiki:Gone" + noPage}},
		"page sections":        {in: "wiki:Page#a [wiki:Page#a b] [[wiki:Page|c]] [[Page#a|d]]"},
		"unknown page link":    {in: "[wiki:Gone a] [[Gone|a]]", want: []string{"[a](Gone.md)" + noPage}},
		"unknown page section": {in: "[[wiki:Gone#a|b]]", want: []string{"[b](<Gone.md#a>)" + noPage}},
		"unknown section text": {in: "wiki:Gone#a", want: []string{"wiki:Gone#a" + noPage}},
		"unknown link in code": {in: "`[a](Gone.md)`"},
		"external .md link":    {in: "[a](https://h/Gone.md) [https://h/Gone.md a] [a](<https://h/G.md#b>)"},
		"reported by export":   {in: "[[#anchor|a]] [[source:trunk/x|a]]"},
		"url links":            {in: "[[http://example.org|a]] [[mailto:a@b.c|a]]"},
		"unknown ticket link":  {in: "[[ticket:9|a]]", want: []string{"ticket:9" + noTicket}},
		"unknown scheme":       {in: "[[Ns:Gone|a]]", want: []string{"Ns:Gone" + noPage}},
		"unknown scheme once":  {in: "[[trac:ticket:9|a]]", want: []string{"trac:ticket:9" + prefix}},
		"other Trac":           {in: "(trac:ticket:5), Trac:ticket:9. **trac:ticket:5**", want: []string{"Trac:ticket:9" + prefix, "trac:ticket:5" + prefix}},
		"other Trac links":     {in: "[trac:ticket:5 a] [[trac:ticket:5|b]] trac:ticket:5", want: []string{"trac:ticket:5" + prefix}},
		"other Trac suffixes":  {in: "x:ticket:5-7 x:ticket:5#comment:2, x:ticket:5:a.png", want: []string{"x:ticket:5#comment:2" + prefix, "x:ticket:5-7" + prefix, "x:ticket:5:a.png" + prefix}},
		"other Trac then own":  {in: "trac:ticket:5,ticket:9", want: []string{"ticket:9" + noTicket, "trac:ticket:5" + prefix}},
		"other Trac comment":   {in: "trac:comment:1:ticket:5 comment:1:ticket:5", want: []string{"trac:comment:1:ticket:5" + prefix}},
		"other Trac page":      {in: `trac:wiki:Page. [trac:wiki:Gone a] trac:wiki:"A B"`, want: []string{`trac:wiki:"A B"` + prefix, "trac:wiki:Gone" + prefix, "trac:wiki:Page" + prefix}},
		"other Trac changeset": {in: "trac:changeset:abcdef12 [genshi:changeset:123456789 a]", want: []string{"genshi:changeset:123456789" + prefix, "trac:changeset:abcdef12" + prefix}},
		"word before a colon":  {in: "see:ticket:5 see: ticket:9", want: []string{"see:ticket:5" + prefix, "ticket:9" + noTicket}},
		"escaped other Trac":   {in: "!trac:ticket:9 !trac:wiki:Gone ![trac:ticket:9 a] `trac:ticket:9` http://h/trac:ticket:9"},
		"older export":         {in: "[a](source:trunk/x.md)", want: []string{"source:trunk/x kept: " + utils.NoLinkForm}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := keptFixture(t, tc.in, "", "")
			writeFixture(t, cfg.References.TicketsFile, `{"tickets":{"1":9,"5":5}}`)
			writeFixture(t, cfg.References.ChangesetsFile, `{"changesets":{"abcdef1234567890":"fedcba"}}`)
			if got := keptMessages(t, cfg); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// The export already warns about a macro that it changed to a page link.
func TestLoadWarningsNamesMacroLinkOnce(t *testing.T) {
	cfg := keptFixture(t, "[[TitleIndex]]", "[[TitleIndex]]", "")
	var export exporter.ConversionWarnings
	_, messages := utils.ConvertTracToMarkdown("[[TitleIndex]]")
	export.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: messages[0]})
	if _, err := export.Write(cfg.ExportOptions.ExportDir); err != nil {
		t.Fatal(err)
	}
	got, _, err := LoadWarnings(cfg) // the wizard and validate
	want := []trac.ConversionWarning{
		{Ticket: 1, Field: trac.FieldDescription, Message: messages[0]},
		{Ticket: 1, Field: trac.FieldComment, Comment: "2", Message: "[TitleIndex](TitleIndex.md) kept: " + noWikiPage},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n got %+v\nwant %+v", err, got, want)
	}
	// The export log.
	if got, err := KeptReferences(cfg); err != nil || !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("export log: %v\n got %+v\nwant %+v", err, got, want[1:])
	}
}

// Warnings of excluded wiki pages are left out, and come back without a new
// export. Everything else stays.
func TestLoadWarningsLeavesOutExcludedPages(t *testing.T) {
	cfg := keptFixture(t, "text", "text", "[[Image(gone.png)]]") // Page.v3 by ann
	wiki := filepath.Join(cfg.ExportOptions.ExportDir, "wiki")
	for file, content := range map[string]string{
		// The latest author decides, as in the import.
		"TracGuide.v1.json": `{"name":"TracGuide","author":"bob","version":1}`,
		"TracGuide.v2.json": `{"name":"TracGuide","author":"trac","version":2}`,
		"TracGuide.v2.md":   "text",
		"Edited.v1.json":    `{"name":"Edited","author":"trac","version":1}`,
		"Edited.v2.json":    `{"name":"Edited","author":"bob","version":2}`,
		"Edited.v2.md":      "text",
	} {
		writeFixture(t, filepath.Join(wiki, file), content)
	}
	var export exporter.ConversionWarnings
	export.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: "m"})
	export.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldComment, Comment: "2", Message: "m"})
	for page, version := range map[string]int64{"Edited": 2, "NoFile": 1, "Page": 3, "TracGuide": 2} {
		export.Add(trac.ConversionWarning{Page: page, Version: version, Field: trac.FieldPage, Message: "m"})
	}
	if _, err := export.Write(cfg.ExportOptions.ExportDir); err != nil {
		t.Fatal(err)
	}
	const tickets = "description comment "
	for _, tc := range []struct {
		name           string
		names, authors []string
		want           string
	}{
		{"nothing excluded", nil, nil, tickets + "Edited NoFile Page Page TracGuide"},
		{"by name", []string{"Page"}, nil, tickets + "Edited NoFile TracGuide"},
		{"by glob", []string{"Trac*"}, nil, tickets + "Edited NoFile Page Page"},
		{"by author", nil, []string{"Trac"}, tickets + "Edited NoFile Page Page"},
		{"no metadata file, by name", []string{"NoF*"}, nil, tickets + "Edited Page Page TracGuide"},
		{"every page", []string{"*"}, nil, strings.TrimSpace(tickets)},
		{"invalid glob", []string{"[abc"}, nil, tickets + "Edited NoFile Page Page TracGuide"},
		{"no longer excluded", nil, nil, tickets + "Edited NoFile Page Page TracGuide"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.ExportOptions.WikiExclude, cfg.ExportOptions.WikiExcludeAuthors = tc.names, tc.authors
			warnings, found, err := LoadWarnings(cfg)
			if err != nil || !found {
				t.Fatalf("found=%v, %v", found, err)
			}
			var got []string
			for _, w := range warnings {
				if w.Page != "" {
					got = append(got, w.Page)
				} else {
					got = append(got, w.Field)
				}
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestKeptReferencesFollowConfigAndMappings(t *testing.T) {
	cfg := keptFixture(t, "ticket:9 [[Image(own.png)]]", "", "")
	if got := keptMessages(t, cfg); len(got) != 1 || !strings.HasPrefix(got[0], "ticket:9 kept") {
		t.Errorf("no mapping: %q", got)
	}
	writeFixture(t, cfg.References.TicketsFile, `{"tickets":{"9":9}}`)
	if got := keptMessages(t, cfg); got != nil {
		t.Errorf("mapping added after the export: %q", got)
	}
	cfg.ImportOptions.ImportAttachments = false
	if got := keptMessages(t, cfg); len(got) != 1 || !strings.HasPrefix(got[0], "[[Image(own.png)]] kept") {
		t.Errorf("attachments off: %q", got)
	}
	cfg.References.Enabled = false
	if got := keptMessages(t, cfg); len(got) != 1 {
		t.Errorf("a reference rewrite turned off is no warning: %q", got)
	}
}

// The warnings must fit what the import really leaves in GitLab, be the same
// before it, after a dry-run and after a resumed run, and follow a new export.
func TestLoadWarningsThroughImportAndRerun(t *testing.T) {
	fake := &fakeTarget{milestoneState: "active"}
	client, target := targetFixture(t, fake.mux())
	cfg := keptFixture(t, "[[Image(own.png)]] [[Image(other.png)]]", "[[Image(own.png)]] [[Image(other.png)]]", "")
	cfg.GitLab, cfg.ImportOptions.UsersFile = target.GitLab, target.ImportOptions.UsersFile
	dir := cfg.ExportOptions.ExportDir
	writeFixture(t, filepath.Join(dir, "tickets", "attachments", "1", "own.png"), "png")

	var export exporter.ConversionWarnings
	export.Add(trac.ConversionWarning{Ticket: 1, Field: trac.FieldDescription, Message: "a macro"})
	if _, err := export.Write(dir); err != nil {
		t.Fatal(err)
	}
	load := func() []trac.ConversionWarning {
		t.Helper()
		got, found, err := LoadWarnings(cfg)
		if err != nil || !found {
			t.Fatalf("found=%v, %v", found, err)
		}
		return got
	}
	before := load()
	if len(before) != 3 {
		t.Fatalf("warnings = %+v, want the macro and two references", before)
	}
	for _, dryRun := range []bool{true, false, false, true} {
		cfg.DryRun = dryRun
		if res, err := ImportIssues(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("issues: %+v, %v", res, err)
		}
		if res, err := ImportNotes(client, cfg); err != nil || res.Failed != 0 {
			t.Fatalf("notes: %+v, %v", res, err)
		}
		if fake.issue != nil {
			if res, err := ImportAttachments(client, cfg); err != nil || res.Failed != 0 {
				t.Fatalf("attachments: %+v, %v", res, err)
			}
		}
		if got := load(); !reflect.DeepEqual(got, before) {
			t.Fatalf("dry-run=%v changed the warnings:\n got %+v\nwant %+v", dryRun, got, before)
		}
	}
	description := fake.issue["description"].(string)
	if strings.Contains(description, "[[Image(own.png)]]") || !strings.Contains(description, "[[Image(other.png)]]") {
		t.Errorf("description = %q", description)
	}
	if len(fake.notes) != 1 || !strings.HasPrefix(fake.notes[0].Body, "![own.png](/uploads/1/file) [[Image(other.png)]]") {
		t.Errorf("notes = %+v", fake.notes)
	}

	writeKeptTicket(t, cfg, "fixed in Trac", "")
	if _, err := (&exporter.ConversionWarnings{}).Write(dir); err != nil {
		t.Fatal(err)
	}
	if got := load(); len(got) != 0 {
		t.Errorf("a new export left stale warnings: %+v", got)
	}
}
