// Package validate compares the Trac export with the GitLab target.
package validate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/labels"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

const tolerance = 2 * time.Second

type Section struct {
	Expected int
	Found    int
	Matched  int
	Failed   int
	Details  []string
}

type Report struct {
	// Target is the GitLab project that was checked, StartedAt when that began.
	Target      state.Target
	StartedAt   time.Time
	Issues      Section
	Notes       Section
	Attachments Section
	Wiki        Section
	Errors      []string
	Warnings    []string
	// Conversion lists the Trac markup the export could not convert exactly,
	// from data/conversion-warnings.json, and the references the importer
	// keeps. Nil when the file is missing and no reference is kept.
	Conversion *exporter.ConversionSummary
	// LeftOut says how many comments the import leaves out and why, "" for none.
	// It is also one of the warnings.
	LeftOut string
	// ExportProblem says why the last export is incomplete, "" when it is not.
	ExportProblem string
	// IncludedAgain names wiki pages the last export left out that are no longer
	// excluded, "" for none. It is also one of the warnings.
	IncludedAgain string
	// Gone names what data/ still has but Trac does not, "" for none. It was not
	// compared and does not change the verdict: leaving it out is correct.
	Gone string
}

func (r *Report) Verdict() string {
	if len(r.Errors) > 0 {
		return "FAIL"
	}
	if len(r.Warnings) > 0 || (r.Conversion != nil && r.Conversion.Warnings > 0) {
		return "PASS WITH WARNINGS"
	}
	return "PASS"
}

func (r *Report) fail(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.Errors = append(r.Errors, msg)
}

// unverified fails for a user lookup GitLab did not answer: once, not for every
// issue of that person.
func (r *Report) unverified(err error) {
	if msg := fmt.Sprintf("%v; who their issues belong to was not checked", err); !slices.Contains(r.Errors, msg) {
		r.Errors = append(r.Errors, msg)
	}
}

func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

// Markdown renders the report.
func (r *Report) Markdown(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Validation — %s\n\n", name)
	if r.Target.Path != "" {
		fmt.Fprintf(&b, "GitLab project: %s on %s\n\n", r.Target.Path, r.Target.URL)
	}
	b.WriteString("| Area | Expected | Found | Matched | Failed |\n")
	b.WriteString("|---|---|---|---|---|\n")
	writeRow(&b, "Issues", r.Issues)
	writeRow(&b, "Notes", r.Notes)
	writeRow(&b, "Attachments", r.Attachments)
	writeRow(&b, "Wiki", r.Wiki)
	b.WriteString("\n")
	if len(r.Errors) > 0 {
		b.WriteString("## Errors\n\n")
		for _, msg := range r.Errors {
			fmt.Fprintf(&b, "- ✗ %s\n", msg)
		}
		b.WriteString("\n")
	}
	if len(r.Warnings) > 0 {
		b.WriteString("## Warnings\n\n")
		for _, msg := range r.Warnings {
			fmt.Fprintf(&b, "- ⚠ %s\n", msg)
		}
		b.WriteString("\n")
	}
	if r.Conversion != nil && r.Conversion.Warnings > 0 {
		writeConversion(&b, r.Conversion)
	}
	if r.Gone != "" {
		fmt.Fprintf(&b, "## Gone from Trac\n\n%s.\n\n", r.Gone)
	}
	fmt.Fprintf(&b, "STATUS: %s\n", r.Verdict())
	return b.String()
}

// Save writes reports/validation.md and records which GitLab project it is
// about. It returns the path of the report.
func (r *Report) Save(projectDir string) (string, error) {
	path := filepath.Join(projectDir, "reports", "validation.md")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(r.Markdown(filepath.Base(projectDir))), 0644); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	return path, state.SaveValidation(projectDir, state.Validation{Target: &r.Target, StartedAt: r.StartedAt})
}

// writeConversion lists the conversion warnings by ticket and wiki page. The
// text named there was kept as it is in Trac; it needs a manual look.
func writeConversion(b *strings.Builder, c *exporter.ConversionSummary) {
	b.WriteString("## Conversion warnings\n\n")
	fmt.Fprintf(b, "%s. The Trac markup named here was kept or changed; check it in GitLab.\n\n", c.Text)
	for _, g := range c.Groups {
		fmt.Fprintf(b, "### %s\n\n", g.Object)
		for _, item := range g.Items {
			fmt.Fprintf(b, "- ⚠ %s: %s\n", item.Where, item.Message)
		}
		b.WriteString("\n")
	}
}

func writeRow(b *strings.Builder, name string, section Section) {
	fmt.Fprintf(b, "| %s | %d | %d | %d | %d |\n", name, section.Expected, section.Found, section.Matched, section.Failed)
}

type noteRecord struct {
	NoteID    int64     `json:"note_id"`
	TicketID  int64     `json:"ticket_id"`
	Author    string    `json:"author"`
	AuthorID  int64     `json:"author_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Target    string    `json:"target"`
}

type noteMap struct {
	Notes []noteRecord `json:"notes"`
}

type attachmentRecord struct {
	TicketID int64  `json:"ticket_id"`
	Page     string `json:"page"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	Target   string `json:"target"`
}

type attachmentMap struct {
	Attachments []attachmentRecord `json:"attachments"`
}

func Run(client *gitlab.Client, cfg *config.Config) (*Report, error) {
	report := &Report{StartedAt: time.Now().UTC()}

	project, err := client.GetProject(cfg.GitLab.ProjectID)
	if err != nil {
		return nil, err
	}
	target := importer.TargetKey(project)
	report.Target = state.Target{Key: target, URL: cfg.GitLab.BaseURL, ID: int(project.ID), Path: project.PathWithNamespace}

	users, _ := identity.LoadFile(cfg.ImportOptions.UsersFile)
	resolver := identity.NewResolver(client, project.ID)
	labelOpts := labels.Options{
		Enabled: cfg.Labels.Enabled,
		Prefix:  cfg.Labels.Prefix,
		Fields:  cfg.Labels.Fields,
	}

	// What an incomplete export lacks cannot show up in the comparison below.
	if problem := state.ExportProblem(cfg.ProjectDir); problem != "" {
		report.ExportProblem = strings.ReplaceAll(problem, "\n", "; ")
		report.fail("the last Trac export is incomplete, so what is missing was not compared; rerun the export, then migrate and validate again: %s", report.ExportProblem)
	}

	if report.IncludedAgain = importer.IncludedAgainText(cfg); report.IncludedAgain != "" {
		report.warn("%s, then migrate and validate again", report.IncludedAgain)
	}

	var doubt string
	if report.Gone, doubt, err = importer.GoneText(cfg); err != nil {
		return nil, err
	}
	if doubt != "" {
		report.warn("%s", doubt)
	}

	tickets, err := loadTickets(cfg)
	// An export that failed before its first ticket leaves no tickets directory.
	if err != nil && (report.ExportProblem == "" || !errors.Is(err, fs.ErrNotExist)) {
		return nil, err
	}
	if err := loadConversion(report, cfg); err != nil {
		return nil, err
	}

	issues := make(map[int64]*gitlab.Issue)
	report.Issues.Expected = len(tickets)
	for _, ticket := range tickets {
		iid := int64(ticket.ID)
		issue, err := client.GetIssue(project.ID, iid)
		if err != nil {
			report.Issues.Failed++
			if errors.Is(err, gitlab.ErrNotFound) {
				report.fail("issue #%d not found", iid)
			} else {
				report.fail("look up issue #%d: %v", iid, err)
			}
			continue
		}
		issues[iid] = issue
		report.Issues.Found++
		report.Issues.Matched++

		checkIssueTimestamps(report, issue, ticket)
		checkIssueAuthor(report, users, resolver, issue, ticket)
		checkIssueOwner(report, users, resolver, issue, ticket, cfg.ImportOptions.AssignOwners)
		checkIssueLabels(report, labelOpts, issue, ticket)
		checkIssueMilestone(report, issue, ticket)
	}

	checkNotes(report, client, cfg, project.ID, target, tickets)
	checkAttachments(report, client, cfg, project.ID, target, tickets, issues)
	checkWiki(report, client, cfg, project.ID, target)

	return report, nil
}

func checkIssueTimestamps(report *Report, issue *gitlab.Issue, ticket importer.IssueRaw) {
	created, err := time.Parse(time.RFC3339, ticket.TimeCreated)
	if err == nil && !closeEnough(issue.CreatedAt, created) {
		report.warn("issue #%d created_at drift: GitLab %v vs Trac %s", ticket.ID, formatTime(issue.CreatedAt), ticket.TimeCreated)
	}
	closed := strings.EqualFold(ticket.Attributes.Status, "closed")
	if closed != (issue.State == "closed") {
		report.warn("issue #%d is %s in GitLab, but the Trac ticket is %s", ticket.ID, issue.State, ticket.Attributes.Status)
		return
	}
	if closed {
		want, err := ticket.ClosedAt()
		if err == nil && !closeEnough(issue.ClosedAt, want) {
			report.warn("issue #%d closed_at drift: GitLab %v vs Trac %s", ticket.ID, formatTime(issue.ClosedAt), want.UTC().Format(time.RFC3339))
		}
	}
}

func checkIssueAuthor(report *Report, users *identity.Mapping, resolver *identity.Resolver, issue *gitlab.Issue, ticket importer.IssueRaw) {
	if users == nil {
		return
	}
	expected, err := importer.ResolveAuthor(users, resolver, ticket.Attributes.Reporter)
	if err != nil {
		report.unverified(err)
		return
	}
	if expected == 0 {
		return
	}
	if issue.Author == nil || issue.Author.ID != expected {
		report.warn("issue #%d author not patched (want user %d)", ticket.ID, expected)
	}
}

// checkIssueOwner warns when an owner is neither the assignee nor named in the
// text and, when owners get assigned, when a mapped owner is not the assignee.
func checkIssueOwner(report *Report, users *identity.Mapping, resolver *identity.Resolver, issue *gitlab.Issue, ticket importer.IssueRaw, assign bool) {
	owner := ticket.Owner()
	if owner == "" {
		return
	}
	expected := int64(0)
	if users != nil {
		var err error
		if expected, err = importer.ResolveAuthor(users, resolver, owner); err != nil {
			report.unverified(err)
			return
		}
	}
	if expected != 0 && importer.IsAssigned(issue, expected) {
		return
	}
	named := strings.Contains(issue.Description, importer.OwnerNote(owner))
	switch {
	case !named:
		report.warn("issue #%d does not keep the Trac owner %s: neither assigned nor named in the text", ticket.ID, owner)
	case assign && expected != 0:
		report.warn("issue #%d is not assigned to the Trac owner %s (want user %d); the text names them", ticket.ID, owner, expected)
	}
}

func checkIssueLabels(report *Report, opts labels.Options, issue *gitlab.Issue, ticket importer.IssueRaw) {
	expected := opts.Names(map[string]string{
		"status":     ticket.Attributes.Status,
		"type":       ticket.Attributes.Type,
		"priority":   ticket.Attributes.Priority,
		"resolution": ticket.Attributes.Resolution,
		"component":  ticket.Attributes.Component,
		"version":    ticket.Attributes.Version,
		"severity":   ticket.Attributes.Severity,
	})
	for _, label := range expected {
		if !contains(issue.Labels, label) {
			report.warn("issue #%d missing label %q", ticket.ID, label)
		}
	}
}

func checkIssueMilestone(report *Report, issue *gitlab.Issue, ticket importer.IssueRaw) {
	want := strings.TrimSpace(ticket.Attributes.Milestone)
	if want == "" || (issue.Milestone != nil && strings.TrimSpace(issue.Milestone.Title) == want) {
		return
	}
	report.warn("issue #%d missing milestone %q", ticket.ID, want)
}

func checkNotes(report *Report, client *gitlab.Client, cfg *config.Config, projectID any, target string, tickets []importer.IssueRaw) {
	noteMap, err := loadNoteMap(cfg, target)
	if err != nil {
		report.fail("read note mapping: %v", err)
		return
	}
	check, err := importer.CheckNotes(cfg, target, tickets)
	if err != nil {
		report.fail("compare comments with notes: %v", err)
		return
	}
	report.Notes.Expected = check.Expected
	report.Notes.Found = len(noteMap.Notes)
	if cfg.ImportOptions.ImportNotes {
		for _, comment := range check.Missing {
			report.Notes.Failed++
			report.fail("%s has no note; rerun the import", comment)
		}
		if report.LeftOut = importer.LeftOutText(cfg, check.LeftOut); report.LeftOut != "" {
			report.warn("%s", report.LeftOut)
		}
	}

	for _, record := range noteMap.Notes {
		notes, err := client.ListIssueNotes(projectID, record.TicketID)
		if err != nil {
			report.Notes.Failed++
			report.fail("list notes for issue #%d: %v", record.TicketID, err)
			continue
		}
		var found *gitlab.Note
		for _, note := range notes {
			if note.ID == record.NoteID {
				found = note
				break
			}
		}
		if found == nil {
			report.Notes.Failed++
			report.fail("note %d on issue #%d not found", record.NoteID, record.TicketID)
			continue
		}
		report.Notes.Matched++
		if !closeEnough(found.CreatedAt, record.CreatedAt) {
			report.warn("note %d created_at drift: GitLab %v vs Trac %v", record.NoteID, formatTime(found.CreatedAt), record.CreatedAt)
		}
		if record.AuthorID > 0 && found.Author.ID != record.AuthorID {
			report.warn("note %d author not patched (want user %d)", record.NoteID, record.AuthorID)
		}
	}
}

func checkAttachments(report *Report, client *gitlab.Client, cfg *config.Config, projectID any, target string, tickets []importer.IssueRaw, issues map[int64]*gitlab.Issue) {
	for _, ticket := range tickets {
		report.Attachments.Expected += len(ticket.Attachments)
	}
	attachmentMap, err := loadAttachmentMap(filepath.Join(cfg.ExportOptions.ExportDir, "trac-attachments.json"), target)
	if err != nil {
		report.fail("read attachment mapping: %v", err)
		return
	}
	// Uploaded before the ticket was deleted in Trac.
	in := importer.LoadInTrac(cfg)
	attachmentMap.Attachments = slices.DeleteFunc(attachmentMap.Attachments, func(r attachmentRecord) bool { return in.TicketGone(r.TicketID) })
	report.Attachments.Found += len(attachmentMap.Attachments)
	for _, record := range attachmentMap.Attachments {
		issue := issues[record.TicketID]
		if issue == nil {
			report.Attachments.Failed++
			report.fail("attachment %q references issue #%d, which is missing or could not be read", record.Filename, record.TicketID)
			continue
		}
		if linkPresent(issue.Description, record) {
			report.Attachments.Matched++
		} else {
			report.warn("attachment %q not linked on issue #%d", record.Filename, record.TicketID)
		}
	}

	wikiMap, err := loadAttachmentMap(filepath.Join(cfg.ExportOptions.ExportDir, "trac-wiki-attachments.json"), target)
	if err != nil {
		report.fail("read wiki attachment mapping: %v", err)
		return
	}
	wikiExpected, _ := importer.WikiPages(cfg)
	wikis, err := client.ListWikis(projectID, true)
	if err != nil {
		report.fail("list wiki pages: %v", err)
		return
	}
	contentBySlug := make(map[string]string, len(wikis))
	for _, page := range wikis {
		contentBySlug[strings.ToLower(page.Slug)] = page.Content
	}
	for name, file := range wikiExpected {
		if cfg.ExportOptions.WikiExcluded(name, file.LatestAuthor()) {
			continue
		}
		report.Attachments.Expected += len(file.Meta.Attachments)
	}
	for _, record := range wikiMap.Attachments {
		// Uploaded before the page was excluded or deleted in Trac.
		if in.PageGone(record.Page) || cfg.ExportOptions.WikiExcluded(record.Page, wikiExpected[record.Page].LatestAuthor()) {
			continue
		}
		report.Attachments.Found++
		if linkPresent(contentBySlug[importer.WikiSlugKey(record.Page)], record) {
			report.Attachments.Matched++
		} else {
			report.warn("wiki attachment %q not linked on %q", record.Filename, record.Page)
		}
	}
}

func checkWiki(report *Report, client *gitlab.Client, cfg *config.Config, projectID any, target string) {
	pages, err := importer.WikiPages(cfg)
	if err != nil {
		report.fail("scan wiki export: %v", err)
		return
	}
	owners, err := importer.LoadWikiOwners(cfg, target)
	if err != nil {
		report.fail("%v", err)
		return
	}
	wikis, err := client.ListWikis(projectID, true)
	if err != nil {
		report.fail("list wiki pages: %v", err)
		return
	}
	report.Wiki.Found = len(wikis)
	// Match by slug: GitLab humanizes the title but keeps the slug equal to the
	// Trac page name.
	bySlug := make(map[string]*gitlab.Wiki, len(wikis))
	for _, page := range wikis {
		bySlug[strings.ToLower(page.Slug)] = page
	}
	names := make([]string, 0, len(pages))
	for name, page := range pages {
		if !cfg.ExportOptions.WikiExcluded(name, page.LatestAuthor()) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	report.Wiki.Expected = len(names)
	for _, name := range names {
		if problem := wikiPageProblem(owners, bySlug[importer.WikiSlugKey(name)], name); problem != "" {
			report.Wiki.Failed++
			report.fail("%s", problem)
		} else {
			report.Wiki.Matched++
		}
	}
}

// wikiPageProblem says why current, the GitLab page with the slug of the Trac
// page name, is not that page, or "" when it is.
func wikiPageProblem(owners *importer.WikiOwners, current *gitlab.Wiki, name string) string {
	if current == nil {
		return fmt.Sprintf("wiki page %q not found", name)
	}
	owner, sameSlug := owners.Owner(current)
	switch {
	case owner == name:
		return ""
	case owner != "":
		return fmt.Sprintf("wiki page %q not found: the GitLab page %q was imported from the Trac page %q", name, current.Slug, owner)
	case len(sameSlug) == 0:
		return fmt.Sprintf("wiki page %q not found: the GitLab page %q comes from another Trac page", name, current.Slug)
	case len(sameSlug) == 1 && sameSlug[0] == name:
		return "" // only the footer differs, so it was edited in GitLab
	default:
		return fmt.Sprintf("wiki page %q may be missing: the GitLab page %q holds only one of the Trac pages %q", name, current.Slug, sameSlug)
	}
}

// loadConversion adds the conversion warnings to the report. An
// export made before they were kept has no file; rerunning it lists them.
func loadConversion(report *Report, cfg *config.Config) error {
	warnings, found, err := importer.LoadWarnings(cfg)
	if err != nil {
		return err
	}
	if !found {
		report.warn("%s is missing: rerun the export to list the Trac markup it could not convert", exporter.ConversionWarningsFile)
		if len(warnings) == 0 {
			return nil
		}
	}
	summary := exporter.Summarize(warnings)
	report.Conversion = &summary
	return nil
}

func loadTickets(cfg *config.Config) ([]importer.IssueRaw, error) {
	files, err := importer.ReadTickets(cfg)
	if err != nil {
		return nil, err
	}
	tickets := make([]importer.IssueRaw, 0, len(files))
	for _, data := range files {
		var ticket importer.IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			return nil, err
		}
		tickets = append(tickets, ticket)
	}
	sort.Slice(tickets, func(i, j int) bool { return tickets[i].ID < tickets[j].ID })
	return tickets, nil
}

func loadNoteMap(cfg *config.Config, target string) (*noteMap, error) {
	var mapping noteMap
	data, err := os.ReadFile(filepath.Join(cfg.ExportOptions.ExportDir, "trac-notes.json"))
	if os.IsNotExist(err) {
		return &mapping, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, err
	}
	mapping.Notes, _ = importer.SplitByTarget(mapping.Notes, target, func(r noteRecord) string { return r.Target })
	in := importer.LoadInTrac(cfg)
	mapping.Notes = slices.DeleteFunc(mapping.Notes, func(r noteRecord) bool { return in.TicketGone(r.TicketID) })
	// Older versions could record one note for two comments.
	seen := map[int64]bool{}
	mapping.Notes = slices.DeleteFunc(mapping.Notes, func(r noteRecord) bool {
		repeated := seen[r.NoteID]
		seen[r.NoteID] = true
		return repeated
	})
	return &mapping, nil
}

func loadAttachmentMap(path, target string) (*attachmentMap, error) {
	var mapping attachmentMap
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &mapping, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, err
	}
	mapping.Attachments, _ = importer.SplitByTarget(mapping.Attachments, target, func(r attachmentRecord) string { return r.Target })
	return &mapping, nil
}

func closeEnough(got *time.Time, want time.Time) bool {
	if got == nil {
		return false
	}
	diff := got.Sub(want)
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}

func formatTime(t *time.Time) string {
	if t == nil {
		return "nil"
	}
	return t.UTC().Format(time.RFC3339)
}

func linkPresent(content string, record attachmentRecord) bool {
	if content == "" {
		return false
	}
	if record.Markdown != "" && strings.Contains(content, record.Markdown) {
		return true
	}
	return record.URL != "" && strings.Contains(content, record.URL)
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
