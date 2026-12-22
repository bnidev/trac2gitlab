package gitlab

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/bnidev/trac2gitlab/internal/config"
	gitlab "gitlab.com/gitlab-org/api/client-go"
)

// GetProjectList retrieves a list of projects from GitLab and prints their IDs and names.
func (c *Client) GetProjectList() error {
	projects, _, err := c.git.Projects.ListProjects(&gitlab.ListProjectsOptions{})
	if err != nil {
		return err
	}
	for _, project := range projects {
		slog.Debug("Project found", "ID", project.ID, "Name", project.Name)
	}
	return nil
}

// GetProject retrieves a specific project by its ID.
func (c *Client) GetProject(id any) (*gitlab.Project, error) {
	project, _, err := c.git.Projects.GetProject(id, &gitlab.GetProjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get project %v: %w", id, err)
	}
	return project, nil
}

// GetTargetProject retrieves the project the configuration names by path, ID or
// both. When both are set they must name the same project, so that no command
// checks one project while another writes to a different one.
func (c *Client) GetTargetProject(cfg config.GitLabConfig) (*gitlab.Project, error) {
	if cfg.ProjectID <= 0 && cfg.Project == "" {
		return nil, errors.New("gitlab.project_id or gitlab.project is required")
	}
	if cfg.ProjectID <= 0 {
		return c.GetProject(cfg.Project)
	}
	byID, err := c.GetProject(cfg.ProjectID)
	if err != nil || cfg.Project == "" {
		return byID, err
	}
	byPath, err := c.GetProject(cfg.Project)
	if err != nil {
		return nil, err
	}
	if byID.ID != byPath.ID {
		return nil, fmt.Errorf("project_id %d (%s) and project %s (ID %d) are different GitLab projects; keep only one of them in migration.yaml, and check GITLAB_PROJECT and GITLAB_PROJECT_ID in .env and the environment",
			cfg.ProjectID, byID.PathWithNamespace, cfg.Project, byPath.ID)
	}
	return byID, nil
}

// GetProjectMembers retrieves the members of a specific project by its ID.
func (c *Client) GetProjectMembers(projectID any) ([]*gitlab.ProjectMember, error) {
	members, _, err := c.git.ProjectMembers.ListAllProjectMembers(projectID, &gitlab.ListProjectMembersOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get members for project %v: %w", projectID, err)
	}

	return members, nil
}

// GetProjectMember retrieves a specific member of a project by project ID and user ID.
func (c *Client) GetProjectMember(projectID any, userID int64) (*gitlab.ProjectMember, error) {
	member, _, err := c.git.ProjectMembers.GetProjectMember(projectID, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get member %d for project %v: %w", userID, projectID, err)
	}

	return member, nil
}

// SetProjectMemberAccessLevel updates a project member's access level.
func (c *Client) SetProjectMemberAccessLevel(projectID any, userID int64, accessLevel gitlab.AccessLevelValue) error {
	if !ValidateAccessLevel(int(accessLevel)) {
		return fmt.Errorf("invalid access level: %d", accessLevel)
	}

	_, _, err := c.git.ProjectMembers.EditProjectMember(projectID, userID, &gitlab.EditProjectMemberOptions{
		AccessLevel: &accessLevel,
	})
	if err != nil {
		return fmt.Errorf("failed to set access level for user %d in project %v: %w", userID, projectID, err)
	}

	return nil
}

// AddProjectMember adds a user to a project with a specified access level.
func (c *Client) AddProjectMember(projectID any, userID int64, accessLevel gitlab.AccessLevelValue) error {
	if !ValidateAccessLevel(int(accessLevel)) {
		return fmt.Errorf("invalid access level: %d", accessLevel)
	}

	_, _, err := c.git.ProjectMembers.AddProjectMember(projectID, &gitlab.AddProjectMemberOptions{
		UserID:      &userID,
		AccessLevel: &accessLevel,
	})
	if err != nil {
		return fmt.Errorf("failed to add user %d to project %v: %w", userID, projectID, err)
	}

	return nil
}

// ValidateAccessLevel checks if the provided access level is valid.
// Valid levels are:
// No access (0)
// Minimal access (5)
// Guest (10)
// Planner (15)
// Reporter (20)
// Developer (30)
// Maintainer (40)
// Owner (50).
func ValidateAccessLevel(level int) bool {
	switch level {
	case 0, 5, 10, 15, 20, 30, 40, 50:
		return true
	default:
		return false
	}
}
