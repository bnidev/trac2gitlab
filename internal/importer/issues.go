package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/labels"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/bnidev/trac2gitlab/pkg/trac"
)

// Result summarises one import phase.
type Result struct {
	Total     int
	Completed int
	Failed    int
	// Skipped counts content deliberately left out, and SkipReason says what and
	// why, so it is reported rather than dropped silently.
	Skipped    int
	SkipReason string
	Errors     []string
}

func (r *Result) fail(err error) {
	r.Failed++
	r.Errors = append(r.Errors, err.Error())
}

func ImportIssues(client *gitlab.Client, config *config.Config) (Result, error) {
	var result Result

	refs, err := LoadReferences(config)
	if err != nil {
		return result, err
	}
	labelOpts := labels.Options{
		Enabled:       config.Labels.Enabled,
		Prefix:        config.Labels.Prefix,
		Fields:        config.Labels.Fields,
		CreateMissing: config.Labels.CreateMissing,
	}
	users, err := identity.LoadFile(config.ImportOptions.UsersFile)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return result, err
		}
		slog.Warn("Identity mapping missing; unresolved reporters get a footer", "path", config.ImportOptions.UsersFile)
		users = nil
	}

	project, err := client.GetProject(config.GitLab.ProjectID)
	if err != nil {
		return result, err
	}
	resolver := identity.NewResolver(client, project.ID)
	owners := &ownerAssigner{enabled: config.ImportOptions.AssignOwners, client: client, projectID: project.ID, users: users, resolver: resolver, refused: map[int64]bool{}}

	slog.Info("Starting issue import...", "project", project.Name, "projectID", project.ID)

	existingIssues, err := client.ListProjectIssues(project.ID)
	if err != nil {
		return result, fmt.Errorf("failed to list existing issues: %w", err)
	}
	slog.Debug("Existing issues", "count", len(existingIssues))

	fmt.Printf("Importing issues for project: %s (ID: %d)\n", project.Name, project.ID)

	issues, err := utils.ReadFilesFromDir(filepath.Join(config.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return result, fmt.Errorf("read tickets: %w", err)
	}
	result.Total = len(issues)

	milestones, err := loadIssueMilestones(client, project.ID)
	if err != nil {
		return result, err
	}

	attachments, err := loadAttachmentIndex(config, TargetKey(project))
	if err != nil {
		return result, err
	}

	for i, issueData := range issues {
		config.ReportProgress(i, len(issues))
		flat, err := ConvertToFlatIssue(issueData, milestones.id, labelOpts)
		if err != nil {
			result.fail(err)
			slog.Error("Skipping issue", "errorMsg", err)
			continue
		}
		fullTitle := issueTitle(refs, flat.Title)
		flat.Title = shortTitle(fullTitle)
		flat.Description = escapeQuickActions(refs.Rewrite(flat.Description))
		if flat.Title != fullTitle {
			slog.Warn("Title is too long for GitLab; the full title goes into the description", "ID", flat.ID)
			flat.Description = strings.TrimSpace("**Full title:** " + fullTitle + "\n\n" + flat.Description)
		}
		authorID := int64(0)
		if users != nil {
			if authorID, err = ResolveAuthor(users, resolver, flat.Reporter); err != nil {
				err = fmt.Errorf("reporter of issue %d: %w", flat.ID, err)
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
		}
		flat.Description = withAuthorFooter(flat.Description, flat.Reporter, flat.CreatedAt, authorID)
		// Attachments uploaded by an earlier run are part of the description, so
		// a rerun does not take their links out and put them back.
		var ticket ticketWithAttachments
		if err := json.Unmarshal(issueData, &ticket); err != nil {
			result.fail(err)
			slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
			continue
		}
		text := flat.Description
		describe := func(ownerInText bool) string {
			description := text
			if ownerInText {
				description = withOwnerFooter(description, flat.Owner)
			}
			// GitLab strips blank space at the end, which would otherwise differ here.
			return linkAttachments(strings.TrimRight(description, " \t\r\n"), ticket, attachments)
		}

		existingIssue, err := client.GetIssue(project.ID, flat.ID)
		if err != nil && !errors.Is(err, gitlab.ErrNotFound) {
			err = fmt.Errorf("look up issue %d: %w", flat.ID, err)
			result.fail(err)
			slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
			continue
		}
		if err != nil {
			ownerID, err := owners.userID(flat.Owner)
			if err != nil {
				err = fmt.Errorf("owner of issue %d: %w", flat.ID, err)
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			flat.Description = describe(flat.Owner != "" && ownerID == 0)
			slog.Debug("Importing new issue", "ID", flat.ID, "Title", flat.Title)
			if config.DryRun {
				slog.Info("dry-run: would create issue", "ID", flat.ID, "Title", flat.Title)
				result.Completed++
				continue
			}

			// Create as the admin client: only admin/owner can set IID and CreatedAt.
			// Author attribution is fixed by the patch pass.
			if err := ensureLabels(client, project.ID, flat.Labels, config); err != nil {
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			if err := milestones.open(flat.MileStoneID); err != nil {
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			labelOptions := gitlab.LabelOptions(flat.Labels)
			createOpts := &gitlab.CreateIssueOptions{
				IID:         &flat.ID,
				Title:       &flat.Title,
				Description: &flat.Description,
				CreatedAt:   flat.CreatedAt,
				MilestoneID: &flat.MileStoneID,
				Labels:      &labelOptions,
			}
			if ownerID != 0 {
				createOpts.AssigneeIDs = &[]int64{ownerID}
			}
			created, err := client.CreateIssue(project.ID, createOpts)
			if err != nil {
				result.fail(err)
				slog.Error("Failed to create issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			if created.IID != flat.ID {
				err := fmt.Errorf("issue %d was created with IID %d: admin/owner rights are required to preserve IIDs", flat.ID, created.IID)
				result.fail(err)
				slog.Error("IID mismatch", "ID", flat.ID, "got", created.IID)
				continue
			}

			if ownerID != 0 && !owners.accepted(created, flat.Owner, ownerID) {
				flat.Description = describe(true)
				if _, err := client.UpdateIssue(project.ID, flat.ID, &gitlab.UpdateIssueOptions{
					Description: &flat.Description,
					UpdatedAt:   flat.UpdatedAt,
				}); err != nil {
					result.fail(err)
					slog.Error("Failed to name the owner in the issue", "ID", flat.ID, "errorMsg", err)
					continue
				}
			}

			// Update the issue status, because it cant be set on create.
			// UpdatedAt backdates closed_at (and the close system note/state event).
			if flat.Status == "closed" {
				slog.Debug("Setting issue status to closed", "ID", flat.ID, "Title", flat.Title)
				stateEvent := "close"
				_, err = client.UpdateIssue(project.ID, flat.ID, &gitlab.UpdateIssueOptions{
					StateEvent: &stateEvent,
					UpdatedAt:  flat.ClosedAt,
				})
				if err != nil {
					result.fail(err)
					slog.Error("Failed to close issue", "ID", flat.ID, "errorMsg", err)
					continue
				}
			}

			slog.Debug("Issue created successfully", "ID", flat.ID, "Title", flat.Title)
			result.Completed++
			continue
		}

		slog.Debug("Issue already exists, checking for updates", "ID", flat.ID, "Title", flat.Title)

		ownerInText, err := owners.assignExisting(existingIssue, flat, config.DryRun)
		if err != nil {
			result.fail(err)
			slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
			continue
		}
		flat.Description = describe(ownerInText)

		updateOpts := &gitlab.UpdateIssueOptions{}
		needsUpdate := false
		if existingIssue.Title != flat.Title {
			updateOpts.Title = &flat.Title
			needsUpdate = true
		}
		// GitLab strips blank space around a description.
		if strings.TrimSpace(existingIssue.Description) != strings.TrimSpace(flat.Description) {
			updateOpts.Description = &flat.Description
			needsUpdate = true
		}
		// INFO: Re-Opening/Closing issues will show up as updates in other GitLab issues (thus their updated_at will change)
		if (existingIssue.State == "closed") != (flat.Status == "closed") {
			newer, err := client.IssueStateChangedAfter(project.ID, flat.ID, *flat.UpdatedAt)
			if err != nil {
				err = fmt.Errorf("read the history of issue %d: %w", flat.ID, err)
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			if newer {
				slog.Warn("Keeping the issue as it is: it was closed or reopened in GitLab after the last change in Trac", "ID", flat.ID, "state", existingIssue.State)
			} else {
				stateEvent := "reopen"
				if flat.Status == "closed" {
					stateEvent = "close"
				}
				updateOpts.StateEvent = &stateEvent
				needsUpdate = true
			}
		}
		if existingIssue.Milestone == nil || existingIssue.Milestone.ID != flat.MileStoneID {
			if flat.MileStoneID != 0 {
				updateOpts.MilestoneID = &flat.MileStoneID
				needsUpdate = true
			}
		}
		if missing := missingLabels(existingIssue.Labels, flat.Labels); len(missing) > 0 {
			if err := ensureLabels(client, project.ID, missing, config); err != nil {
				result.fail(err)
				slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
			labelOptions := gitlab.LabelOptions(missing)
			updateOpts.AddLabels = &labelOptions
			needsUpdate = true
		}

		if needsUpdate && config.DryRun {
			slog.Info("dry-run: would update issue", "ID", flat.ID, "Title", flat.Title)
			result.Completed++
			continue
		}
		if needsUpdate {
			slog.Debug("Updating existing issue", "ID", flat.ID, "Title", flat.Title)
			updateOpts.UpdatedAt = flat.UpdatedAt
			if updateOpts.StateEvent != nil && *updateOpts.StateEvent == "close" {
				// UpdatedAt backdates closed_at, which is the date of the close.
				updateOpts.UpdatedAt = flat.ClosedAt
			}
			if updateOpts.MilestoneID != nil {
				if err := milestones.open(flat.MileStoneID); err != nil {
					result.fail(err)
					slog.Error("Skipping issue", "ID", flat.ID, "errorMsg", err)
					continue
				}
			}
			if _, err := client.UpdateIssue(config.GitLab.ProjectID, flat.ID, updateOpts); err != nil {
				result.fail(err)
				slog.Error("Failed to update issue", "ID", flat.ID, "errorMsg", err)
				continue
			}
		} else {
			slog.Debug("No updates needed for existing issue", "ID", flat.ID, "Title", flat.Title)
		}
		result.Completed++
	}

	if err := milestones.closeAgain(); err != nil {
		result.fail(err)
		slog.Error("Failed to restore milestones", "errorMsg", err)
	}
	warnUnresolvedChangesets(refs)
	return result, nil
}

type IssueRaw struct {
	ID          int    `json:"ID"`
	TimeCreated string `json:"TimeCreated"`
	TimeChanged string `json:"TimeChanged"`
	Attributes  struct {
		Summary     string `json:"summary"`
		Time        string `json:"time"`
		Owner       string `json:"owner"`
		Reporter    string `json:"reporter"`
		Description string `json:"description"`
		Status      string `json:"status"`
		Milestone   string `json:"milestone"`
		Type        string `json:"type"`
		Priority    string `json:"priority"`
		Resolution  string `json:"resolution"`
		Component   string `json:"component"`
		Version     string `json:"version"`
		Severity    string `json:"severity"`
		Keywords    string `json:"keywords"`
	} `json:"Attributes"`
	Attachments   []trac.Attachment     `json:"Attachments"`
	Comments      []trac.ChangeLogEntry `json:"Comments"`
	StatusChanges []trac.ChangeLogEntry `json:"StatusChanges"`
}

// ClosedAt is when the ticket was last set to closed. A ticket without such a
// change, or an export from before status changes were kept, falls back to its
// last change.
func (r IssueRaw) ClosedAt() (time.Time, error) {
	var closed time.Time
	for _, change := range r.StatusChanges {
		if change.NewValue != nil && *change.NewValue == "closed" && change.Time.After(closed) {
			closed = change.Time
		}
	}
	if !closed.IsZero() {
		return closed, nil
	}
	return time.Parse(time.RFC3339, r.TimeChanged)
}

type IssueFlat struct {
	ID          int64
	Title       string
	Description string
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
	ClosedAt    *time.Time
	Reporter    string
	Owner       string
	Status      string
	MileStoneID int64
	Labels      []string
}

func ConvertToFlatIssue(data []byte, milestoneID func(title string) int64, labelOpts labels.Options) (*IssueFlat, error) {
	var raw IssueRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal raw issue: %w", err)
	}

	createdAt, err := time.Parse(time.RFC3339, raw.TimeCreated)
	if err != nil {
		return nil, fmt.Errorf("parse CreatedAt: %w", err)
	}

	updatedAt, err := time.Parse(time.RFC3339, raw.TimeChanged)
	if err != nil {
		return nil, fmt.Errorf("parse UpdatedAt: %w", err)
	}

	closedAt, err := raw.ClosedAt()
	if err != nil {
		return nil, fmt.Errorf("parse ClosedAt: %w", err)
	}

	flat := &IssueFlat{
		ID:          int64(raw.ID),
		Title:       raw.Attributes.Summary,
		CreatedAt:   &createdAt,
		UpdatedAt:   &updatedAt,
		ClosedAt:    &closedAt,
		Reporter:    raw.Attributes.Reporter,
		Owner:       raw.Owner(),
		Description: raw.Attributes.Description,
		Status:      raw.Attributes.Status,
		MileStoneID: milestoneID(raw.Attributes.Milestone),
		Labels: labelOpts.Names(map[string]string{
			"status":     raw.Attributes.Status,
			"type":       raw.Attributes.Type,
			"priority":   raw.Attributes.Priority,
			"resolution": raw.Attributes.Resolution,
			"component":  raw.Attributes.Component,
			"version":    raw.Attributes.Version,
			"severity":   raw.Attributes.Severity,
		}),
	}

	return flat, nil
}

func ensureLabels(client *gitlab.Client, projectID any, names []string, cfg *config.Config) error {
	if !cfg.Labels.Enabled || !cfg.Labels.CreateMissing || len(names) == 0 || cfg.DryRun {
		return nil
	}
	return labels.Ensure(client, projectID, names)
}

func missingLabels(existing, desired []string) []string {
	have := make(map[string]bool, len(existing))
	for _, label := range existing {
		have[label] = true
	}
	var missing []string
	for _, label := range desired {
		if !have[label] {
			missing = append(missing, label)
		}
	}
	return missing
}

func withAuthorFooter(description, author string, at *time.Time, authorID int64) string {
	if authorID != 0 || strings.TrimSpace(author) == "" || at == nil {
		return description
	}
	footer := fmt.Sprintf("\n\n---\n_Originally by %s at %s_", author, at.UTC().Format(time.RFC3339))
	if strings.Contains(description, footer) {
		return description
	}
	return strings.TrimRight(description, "\n") + footer
}
