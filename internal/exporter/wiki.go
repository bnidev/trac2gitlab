package exporter

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/state"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// excludedError signals that a page was skipped on purpose, so the caller does
// not treat it as a failure.
type excludedError state.ExcludedPage

func (excludedError) Error() string { return "wiki page excluded" }

// ExportWiki exports wiki pages from Trac and saves them as Markdown files. It
// returns the latest version of every other page in Trac, and the excluded pages,
// sorted by name; their files of an earlier export stay as they are.
func ExportWiki(client *trac.Client, config *config.Config) (map[string]int64, []state.ExcludedPage, error) {
	slog.Info("Starting wiki export...")

	pages, err := client.GetWikiPageNames()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get wiki page names: %w", err)
	}
	if len(pages) == 0 {
		slog.Info("No wiki pages found, skipping export.")
		return map[string]int64{}, nil, nil
	}

	slog.Debug("Wiki pages found", "count", len(pages))

	wikiDir := filepath.Join(config.ExportOptions.ExportDir, "wiki")
	if err := os.MkdirAll(wikiDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create wiki directory: %w", err)
	}

	const concurrency = 10
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed failures
	var excluded []state.ExcludedPage
	versions := make(map[string]int64, len(pages))
	done := 0
	config.ReportProgress(0, len(pages))

	for pageIndex, pageName := range pages {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, pName string) {
			defer wg.Done()
			defer func() { <-sem }()

			latest, err := exportWikiPage(client, wikiDir, pName, idx, len(pages), config)
			mu.Lock()
			done++
			config.ReportProgress(done, len(pages))
			mu.Unlock()
			var skipped excludedError
			if errors.As(err, &skipped) {
				mu.Lock()
				excluded = append(excluded, state.ExcludedPage(skipped))
				mu.Unlock()
				return
			}
			if err != nil {
				failed.add("wiki page %q: %v", pName, err)
				return
			}
			mu.Lock()
			versions[cmp.Or(latest.Name, pName)] = latest.Version
			mu.Unlock()
		}(pageIndex, pageName)
	}

	wg.Wait()
	slog.Info("Wiki export finished", "count", len(pages)-len(excluded), "excluded", len(excluded))
	slices.SortFunc(excluded, func(a, b state.ExcludedPage) int { return strings.Compare(a.Name, b.Name) })
	return versions, excluded, failed.err()
}

// exportWikiPage writes all versions of a page and returns the latest one.
func exportWikiPage(client *trac.Client, wikiDir, pageName string, pageIndex, totalPages int, config *config.Config) (*trac.WikiPage, error) {
	wikiMeta, err := client.GetWikiPageInfo(pageName)
	if err != nil {
		return nil, fmt.Errorf("failed to get wiki page info for %q: %w", pageName, err)
	}

	if config.ExportOptions.WikiExcluded(pageName, wikiMeta.Author) {
		slog.Info("Skipping excluded wiki page", "page", pageName, "author", wikiMeta.Author)
		return nil, excludedError{Name: pageName, Author: wikiMeta.Author}
	}

	slog.Debug("Exporting wiki page", "current", pageIndex+1, "total", totalPages, "page", pageName)

	var errs []error
	for version := int64(1); version <= wikiMeta.Version; version++ {
		content, err := client.GetWikiPageVersion(pageName, version, version == wikiMeta.Version)
		if err != nil {
			errs = append(errs, fmt.Errorf("version %d: %w", version, err))
			continue
		}

		if content == nil {
			slog.Warn("Wiki page version empty or not found", "page", pageName, "version", version)
			continue
		}

		filename := filepath.Join(wikiDir, fmt.Sprintf("%s.v%d.md", pageName, version))

		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			return nil, fmt.Errorf("failed to create directories for wiki page %q: %w", pageName, err)
		}

		// Write content to file
		file, err := os.Create(filename)
		if err != nil {
			return nil, fmt.Errorf("failed to create file for wiki page %q version %d: %w", pageName, version, err)
		}

		if _, err := file.WriteString(*content); err != nil {
			if cerr := file.Close(); cerr != nil {
				slog.Warn("Failed to close file for wiki page", "page", pageName, "version", version, "error", cerr)
			}
			return nil, fmt.Errorf("failed to write content for wiki page %q version %d: %w", pageName, version, err)
		}

		if cerr := file.Close(); cerr != nil {
			slog.Warn("Failed to close file for wiki page", "page", pageName, "version", version, "error", cerr)
		}

		// Write metadata to file
		meta, err := client.GetWikiPageInfoVersion(pageName, version)
		if err != nil {
			errs = append(errs, fmt.Errorf("metadata of version %d: %w", version, err))
			continue
		}

		metaFile := filepath.Join(wikiDir, fmt.Sprintf("%s.v%d.json", pageName, version))
		metaFileHandle, err := os.Create(metaFile)
		if err != nil {
			return nil, fmt.Errorf("failed to create metadata file for wiki page %q version %d: %w", pageName, version, err)
		}

		if err := json.NewEncoder(metaFileHandle).Encode(meta); err != nil {
			if cerr := metaFileHandle.Close(); cerr != nil {
				slog.Warn("Failed to close metadata file", "page", pageName, "version", version, "error", cerr)
			}
			return nil, fmt.Errorf("failed to write metadata for wiki page %q version %d: %w", pageName, version, err)
		}

		if cerr := metaFileHandle.Close(); cerr != nil {
			slog.Warn("Failed to close metadata file", "page", pageName, "version", version, "error", cerr)
		}
	}

	// Export attachments once per page
	if len(wikiMeta.Attachments) > 0 && config.ExportOptions.IncludeAttachments {
		slog.Debug("Exporting attachments for wiki page", "page", pageName, "count", len(wikiMeta.Attachments))

		attachmentsDir := filepath.Join(wikiDir, "attachments", pageName)
		if err := os.MkdirAll(attachmentsDir, 0755); err != nil {
			errs = append(errs, fmt.Errorf("create attachments directory: %w", err))
		} else {
			for _, att := range wikiMeta.Attachments {
				content, err := trac.GetAttachment(client, trac.ResourceWiki, pageName, att.Filename)
				if err != nil {
					errs = append(errs, fmt.Errorf("attachment %q: %w", att.Filename, err))
					continue
				}
				safeFilename := filepath.Base(att.Filename)
				attPath := filepath.Join(attachmentsDir, safeFilename)

				if err := os.WriteFile(attPath, content, 0644); err != nil {
					errs = append(errs, fmt.Errorf("write attachment %q: %w", att.Filename, err))
					continue
				}

				slog.Debug("Attachment written", "page", pageName, "filename", att.Filename)
			}
		}
	}

	return wikiMeta, errors.Join(errs...)
}
