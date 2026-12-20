package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/importer"
)

// minInstallBurst is how many untouched pages by one author on one day it
// takes before the wizard suggests that author is Trac's system account.
const minInstallBurst = 5

// WikiPageRow is one exported wiki page with the exclusion verdict the
// importer and validator would reach for it.
type WikiPageRow struct {
	Name     string `json:"name"`
	Author   string `json:"author"` // author of the latest revision
	Versions int64  `json:"versions"`
	Excluded bool   `json:"excluded"`
	Reason   string `json:"reason"`
}

// WikiAuthorRow groups pages by latest-revision author, the unit
// wiki_exclude_authors works on.
type WikiAuthorRow struct {
	Author    string `json:"author"`
	Pages     int    `json:"pages"`
	Excluded  bool   `json:"excluded"`  // listed in wiki_exclude_authors
	Suggested bool   `json:"suggested"` // looks like Trac's install-time account
}

// handleWiki summarizes the exported wiki for the exclusion panel using the
// rules saved in migration.yaml. It is read-only.
func (s *Server) handleWiki(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.writeWikiSummary(w, cfg, cfg.ExportOptions)
}

// handleWikiPreview answers "what would these rules do?" for a draft the user
// has not saved. Same summary as handleWiki, computed by the same function, so
// the panel never reimplements the rule. Nothing is written. An invalid
// pattern does not fail the preview: it matches nothing, as in the engine, and
// is listed in invalidExclude so the panel can point at it.
func (s *Server) handleWikiPreview(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	form, err := decodeWikiForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	opts := cfg.ExportOptions
	opts.WikiExclude = form.Exclude
	opts.WikiExcludeAuthors = form.ExcludeAuthors
	s.writeWikiSummary(w, cfg, opts)
}

// writeWikiSummary reads the exported pages and reports the verdict opts gives
// each one, via the same config predicate the exporter, importer and validator
// use.
func (s *Server) writeWikiSummary(w http.ResponseWriter, cfg config.Config, opts config.ExportOptions) {
	pages, err := importer.CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := map[string]any{
		"exists":         len(pages) > 0,
		"exclude":        nonNil(opts.WikiExclude),
		"excludeAuthors": nonNil(opts.WikiExcludeAuthors),
		"invalidExclude": invalidPatterns(opts.WikiExclude),
		"pages":          []WikiPageRow{},
		"authors":        []WikiAuthorRow{},
		"total":          len(pages),
		"excluded":       0,
		"kept":           len(pages),
	}
	if len(pages) == 0 {
		writeJSON(w, out)
		return
	}

	type burst struct {
		pages  int
		allV1  bool
		days   map[string]bool
		latest string
	}
	rows := make([]WikiPageRow, 0, len(pages))
	byAuthor := map[string]*burst{}
	excluded := 0
	for name, p := range pages {
		reason := opts.WikiExclusionReason(name, p.Meta.Author)
		rows = append(rows, WikiPageRow{
			Name: name, Author: p.Meta.Author, Versions: p.Meta.Version,
			Excluded: reason != "", Reason: reason,
		})
		if reason != "" {
			excluded++
		}
		key := strings.ToLower(strings.TrimSpace(p.Meta.Author))
		b := byAuthor[key]
		if b == nil {
			b = &burst{allV1: true, days: map[string]bool{}, latest: p.Meta.Author}
			byAuthor[key] = b
		}
		b.pages++
		b.allV1 = b.allV1 && p.Meta.Version == 1
		b.days[p.Meta.LastModified.UTC().Format("2006-01-02")] = true
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })

	authors := make([]WikiAuthorRow, 0, len(byAuthor))
	for _, b := range byAuthor {
		authors = append(authors, WikiAuthorRow{
			Author:    b.latest,
			Pages:     b.pages,
			Excluded:  opts.WikiAuthorExcluded(b.latest),
			Suggested: b.pages >= minInstallBurst && b.allV1 && len(b.days) == 1,
		})
	}
	sort.Slice(authors, func(i, j int) bool {
		if authors[i].Pages != authors[j].Pages {
			return authors[i].Pages > authors[j].Pages
		}
		return authors[i].Author < authors[j].Author
	})

	out["pages"] = rows
	out["authors"] = authors
	out["excluded"] = excluded
	out["kept"] = len(pages) - excluded
	writeJSON(w, out)
}

type wikiExclusionsForm struct {
	Exclude        []string `json:"exclude"`
	ExcludeAuthors []string `json:"excludeAuthors"`
}

// handlePutWikiExclusions saves the two exclusion lists into migration.yaml.
// Only those keys are written, so the file stays valid for the CLI, which
// reads exactly these keys.
func (s *Server) handlePutWikiExclusions(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	if _, err := config.LoadProject(dir); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	form, err := decodeWikiForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for _, g := range form.Exclude {
		if err := config.WikiPatternError(g); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	err = writeConfig(dir, []configUpdate{
		{[]string{"export_options", "wiki_exclude"}, form.Exclude},
		{[]string{"export_options", "wiki_exclude_authors"}, form.ExcludeAuthors},
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.log(r, "wiki exclusions saved", "projectDir", dir)
	writeJSON(w, map[string]any{"ok": true})
}

// handleWikiPattern checks one exclude pattern before the panel adds it, with
// the same rule saving enforces, so a bad pattern never enters the list.
func (s *Server) handleWikiPattern(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pattern string `json:"pattern"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON pattern", http.StatusBadRequest)
		return
	}
	if err := config.WikiPatternError(strings.TrimSpace(body.Pattern)); err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// invalidPattern is an exclude pattern path.Match rejects, with the reason.
type invalidPattern struct {
	Pattern string `json:"pattern"`
	Error   string `json:"error"`
}

// invalidPatterns lists the patterns in globs that can never match.
func invalidPatterns(globs []string) []invalidPattern {
	out := []invalidPattern{}
	for _, g := range globs {
		if err := config.WikiPatternError(g); err != nil {
			out = append(out, invalidPattern{Pattern: g, Error: err.Error()})
		}
	}
	return out
}

// decodeWikiForm reads a draft rule set and cleans both lists.
func decodeWikiForm(r *http.Request) (wikiExclusionsForm, error) {
	var form wikiExclusionsForm
	if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
		return form, errors.New("invalid JSON wiki exclusions")
	}
	form.Exclude = cleanList(form.Exclude)
	form.ExcludeAuthors = cleanList(form.ExcludeAuthors)
	return form, nil
}

// cleanList trims entries, drops empty and duplicate ones, and never returns
// nil, so an empty list is written as [] rather than null.
func cleanList(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
