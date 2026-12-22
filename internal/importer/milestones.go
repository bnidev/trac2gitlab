package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"

	gitlabClient "gitlab.com/gitlab-org/api/client-go"
)

// milestoneInput is an exported Trac milestone.
type milestoneInput struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	DueDate       string `json:"due_date"`       // format: "2025-07-24T16:00:00Z"
	CompletedDate string `json:"completed_date"` // format: "2025-07-24T16:00:00Z"
}

// milestoneUpdate returns what a run changes on an existing milestone, or nil.
func milestoneUpdate(existing *gitlab.Milestone, input milestoneInput) (*gitlab.UpdateMilestoneOptions, error) {
	updateOpts := &gitlab.UpdateMilestoneOptions{}
	needsUpdate := false

	if input.Description != "" && existing.Description != input.Description {
		updateOpts.Description = &input.Description
		needsUpdate = true
	}

	if input.DueDate != "" {
		dueDate, err := time.Parse(time.RFC3339, input.DueDate)
		if err != nil {
			return nil, fmt.Errorf("failed to parse due date %q: %w", input.DueDate, err)
		}
		parsedDueDate, err := gitlabClient.ParseISOTime(dueDate.Format("2006-01-02"))
		if err != nil {
			return nil, fmt.Errorf("failed to parse due date %q: %w", input.DueDate, err)
		}
		if existing.DueDate == nil || *existing.DueDate != parsedDueDate {
			updateOpts.DueDate = &parsedDueDate
			needsUpdate = true
		}
	}

	if input.CompletedDate != "" && existing.State != "closed" {
		var stateEvent = "close"
		updateOpts.StateEvent = &stateEvent
		needsUpdate = true
	}

	if input.CompletedDate == "" && existing.State == "closed" {
		var stateEvent = "activate"
		updateOpts.StateEvent = &stateEvent
		needsUpdate = true
	}

	if !needsUpdate {
		return nil, nil
	}
	return updateOpts, nil
}

func ImportMilestones(client *gitlab.Client, config *config.Config) (Result, error) {
	var result Result

	project, err := client.GetProject(config.GitLab.ProjectID)
	if err != nil {
		return result, err
	}

	slog.Info("Starting milestone import...", "project", project.Name, "projectID", project.ID)

	existingMilestones, err := client.ListMilestones(project.ID)
	if err != nil {
		return result, fmt.Errorf("failed to list existing milestones: %w", err)
	}

	if len(existingMilestones) > 0 {
		slog.Debug("Existing milestones found", "count", len(existingMilestones))
	} else {
		slog.Debug("No existing milestones found for project", "projectID", project.ID)
	}

	fmt.Printf("Importing milestones for project: %s (ID: %d)\n", project.Name, project.ID)

	// Import milestones from exported Trac data
	milestones, err := readMilestones(config)
	if err != nil {
		return result, err
	}

	records, err := loadMilestoneMapping(config)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	target := TargetKey(project)

	for i, input := range milestones {
		config.ReportProgress(i, len(milestones))
		result.Total++

		var dueDate time.Time
		if input.DueDate != "" {
			dueDate, err = time.Parse(time.RFC3339, input.DueDate)
			if err != nil {
				return result, fmt.Errorf("failed to parse due date %q: %w", input.DueDate, err)
			}
		}

		// Check if input.Name is in the list of existing milestones
		milestoneExists := false
		if len(existingMilestones) > 0 {
			for _, existing := range existingMilestones {
				if existing.Title == input.Name {
					milestoneExists = true
					result.Completed++
					slog.Debug("Found existing milestone, skipping creation", "title", existing.Title, "id", existing.ID)

					slog.Debug("Checking if existing milestone needs update", "title", existing.Title, "id", existing.ID)
					updateOpts, err := milestoneUpdate(existing, input)
					if err != nil {
						return result, err
					}

					// An interrupted run created it but did not record its ID.
					if record := records.pending(target, input.Name); record != nil && !config.DryRun && records.owns(target, existing, updateOpts) {
						record.MilestoneID = existing.ID
						if err := saveMilestoneMapping(config, records); err != nil {
							return result, err
						}
					}

					if updateOpts != nil {
						if config.DryRun {
							slog.Info("dry-run: would update milestone", "title", existing.Title, "id", existing.ID)
						} else {
							slog.Debug("Updating existing milestone", "title", existing.Title, "id", existing.ID)
							_, err = client.UpdateMilestone(project.ID, existing.ID, updateOpts)
							if err != nil {
								return result, fmt.Errorf("failed to update milestone: %w", err)
							}
							slog.Info("Milestone updated successfully", "title", existing.Title, "id", existing.ID)
						}
					} else {
						slog.Debug("No updates needed for existing milestone", "title", existing.Title, "id", existing.ID)
					}

					break
				}
			}
		}

		if !milestoneExists {
			if config.DryRun {
				slog.Info("dry-run: would create milestone", "title", input.Name)
				result.Completed++
				continue
			}
			opts := &gitlab.MilestoneOptions{
				Title:       input.Name,
				Description: input.Description,
				DueDate:     (*gitlab.ISOTime)(&dueDate),
			}

			// Recorded first, so that a run that dies here still knows it as its own.
			record := records.pending(target, input.Name)
			if record == nil {
				records.Milestones = append(records.Milestones, milestoneRecord{Name: input.Name, Target: target})
				record = &records.Milestones[len(records.Milestones)-1]
			}
			if err := saveMilestoneMapping(config, records); err != nil {
				return result, err
			}

			milestone, err := client.CreateMilestone(project.ID, opts)
			if err != nil {
				return result, fmt.Errorf("failed to create milestone: %s", err)
			}
			record.MilestoneID = milestone.ID
			if err := saveMilestoneMapping(config, records); err != nil {
				return result, err
			}
			result.Completed++

			slog.Info("Milestone created successfully", "title", milestone.Title, "id", milestone.ID)

			// close milestone if CompletedDate is provided
			if input.CompletedDate != "" {
				var stateEvent = "close"

				updateOpts := &gitlab.UpdateMilestoneOptions{
					StateEvent: &stateEvent,
				}
				_, err = client.UpdateMilestone(project.ID, milestone.ID, updateOpts)
				if err != nil {
					slog.Error("Failed to close milestone", "title", milestone.Title, "id", milestone.ID, "error", err)
				} else {
					slog.Info("Milestone closed successfully", "title", milestone.Title, "id", milestone.ID)
				}
			}
		}
	}

	slog.Info("Milestone import completed", "count", result.Completed)
	return result, nil
}
