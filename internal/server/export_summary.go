package server

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/exporter"
	"github.com/bnidev/trac2gitlab/internal/importer"
)

// handleExportSummary counts what the export wrote to data/, so the Export
// step can show it. It is read-only and never contacts Trac.
func (s *Server) handleExportSummary(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(filepath.Join(cfg.ExportOptions.ExportDir, "tickets")); err != nil {
		writeJSON(w, map[string]any{"exists": false})
		return
	}
	res, err := discover.Run(&cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// No file means an export made before conversion warnings were kept. Kept
	// references are found without it.
	var conversion *exporter.ConversionSummary
	warnings, found, err := importer.LoadWarnings(&cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if found || len(warnings) > 0 {
		summary := exporter.Summarize(warnings)
		conversion = &summary
	}
	_, err = os.Stat(cfg.References.ChangesetsFile)
	writeJSON(w, map[string]any{
		"conversion": conversion,
		"changesets": map[string]any{
			"imported": res.ChangesetsImported,
			"leftOut":  res.ChangesetsLeftOut,
			"text":     importer.LeftOutText(&cfg, res.ChangesetsLeftOut),
			// Where to put the mapping, "" when it is there or not used.
			"missingFile": missingFile(&cfg, err),
		},
		"exists":       true,
		"tickets":      res.Tickets,
		"comments":     res.Comments,
		"attachments":  res.Attachments,
		"wikiPages":    res.WikiPages,
		"wikiExcluded": res.WikiExcluded,
	})
}

// missingFile returns the path of the changeset mapping, relative to the project
// where possible, if statErr says that there is no such file.
func missingFile(cfg *config.Config, statErr error) string {
	path := cfg.References.ChangesetsFile
	if !cfg.References.Enabled || !os.IsNotExist(statErr) {
		return ""
	}
	if rel, err := filepath.Rel(cfg.ProjectDir, path); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return path
}
