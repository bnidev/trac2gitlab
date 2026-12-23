package exporter

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// ExportTickets exports tickets from Trac and saves them as JSON files. It
// returns the IDs of all tickets in Trac, also of closed ones it does not export.
func ExportTickets(client *trac.Client, config *config.Config) ([]int, error) {
	slog.Info("Starting ticket export...")

	query := "max=0"
	if !config.ExportOptions.IncludeClosedTickets {
		query += "&status!=closed"
	}

	ids, err := client.GetAllTicketIDs(query)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket IDs: %w", err)
	}
	inTrac := ids
	if !config.ExportOptions.IncludeClosedTickets {
		if inTrac, err = client.GetAllTicketIDs("max=0"); err != nil {
			return nil, fmt.Errorf("failed to get all ticket IDs: %w", err)
		}
	}

	ticketsDir := filepath.Join(config.ExportOptions.ExportDir, "tickets")
	if err := os.MkdirAll(ticketsDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create tickets directory: %w", err)
	}

	slog.Debug("Tickets found", "count", len(ids))

	const maxWorkers = 10
	var failed failures
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	config.ReportProgress(0, len(ids))
	ticketChan := make(chan int, len(ids))

	for range make([]struct{}, maxWorkers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range ticketChan {
				if err := exportSingleTicket(client, ticketsDir, id, config.ExportOptions.IncludeAttachments); err != nil {
					failed.add("ticket #%d: %v", id, err)
				}
				mu.Lock()
				done++
				config.ReportProgress(done, len(ids))
				mu.Unlock()
			}
		}()
	}

	for _, id := range ids {
		ticketChan <- id
	}
	close(ticketChan)

	wg.Wait()

	slog.Info("Ticket export finished", "count", len(ids))
	return append([]int{}, inTrac...), failed.err()
}

// exportSingleTicket exports a single ticket and its attachments
func exportSingleTicket(client *trac.Client, ticketsDir string, id int, includeAttachments bool) error {
	slog.Debug("Exporting ticket", "ticketID", id)
	ticket, err := client.GetTicket(id)
	if err != nil {
		return fmt.Errorf("failed to fetch ticket: %w", err)
	}

	// Write ticket JSON
	filename := filepath.Join(ticketsDir, fmt.Sprintf("ticket-%d.json", id))
	file, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(ticket); err != nil {
		_ = file.Close()
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to close file: %w", err)
	}

	// Download attachments
	if includeAttachments && len(ticket.Attachments) > 0 {
		attachmentsDir := filepath.Join(ticketsDir, "attachments", fmt.Sprintf("%d", id))
		if err := os.MkdirAll(attachmentsDir, 0755); err != nil {
			return fmt.Errorf("failed to create attachments directory for ticket #%d: %w", id, err)
		}

		var attWg sync.WaitGroup
		attErrs := make(chan error, len(ticket.Attachments))

		for _, att := range ticket.Attachments {
			att := att
			attWg.Add(1)
			go func() {
				defer attWg.Done()

				content, err := trac.GetAttachment(client, trac.ResourceTicket, id, att.Filename)
				if err != nil {
					attErrs <- fmt.Errorf("failed to download attachment %q for ticket #%d: %w", att.Filename, id, err)
					return
				}

				safeFilename := filepath.Base(att.Filename)
				attPath := filepath.Join(attachmentsDir, safeFilename)

				if err := os.WriteFile(attPath, content, 0644); err != nil {
					attErrs <- fmt.Errorf("failed to write attachment %q for ticket #%d: %w", att.Filename, id, err)
					return
				}
			}()
		}

		attWg.Wait()
		close(attErrs)

		var errs []error
		for err := range attErrs {
			errs = append(errs, err)
		}
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
	}

	return nil
}
