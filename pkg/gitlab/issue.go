package gitlab

import (
	"time"

	gitlab_client "gitlab.com/gitlab-org/api/client-go"
)

// Issue represents a GitLab issue, here it is aliased to the GitLab client type for easier usage.
type Issue = gitlab_client.Issue

// IssueAssignee is a user an issue is assigned to.
type IssueAssignee = gitlab_client.IssueAssignee

// ErrNotFound means GitLab answered 404. Any other error says nothing about
// whether the object exists.
var ErrNotFound = gitlab_client.ErrNotFound

// GetIssue retrieves a specific issue by its ID from the specified project. The
// error wraps ErrNotFound when GitLab has no such issue.
func (c *Client) GetIssue(projectID any, issueID int64) (*Issue, error) {
	issue, _, err := c.git.Issues.GetIssue(projectID, issueID)
	if err != nil {
		return nil, err
	}
	return issue, nil
}

// CreateIssueOptions defines the options for creating a new issue in GitLab, here it is aliased to the GitLab client type for easier usage.
type CreateIssueOptions = gitlab_client.CreateIssueOptions

// CreateIssue creates a new issue in the specified project with the provided options.
func (c *Client) CreateIssue(projectID any, opts *gitlab_client.CreateIssueOptions) (*Issue, error) {
	issue, _, err := c.git.Issues.CreateIssue(projectID, opts)
	if err != nil {
		return nil, err
	}
	return issue, nil
}

// UpdateIssueOptions defines the options for updating an existing issue in GitLab, here it is aliased to the GitLab client type for easier usage.
type UpdateIssueOptions = gitlab_client.UpdateIssueOptions

// UpdateIssue updates an existing issue in the specified project with the provided options.
func (c *Client) UpdateIssue(projectID any, issueID int64, opts *gitlab_client.UpdateIssueOptions) (*Issue, error) {
	issue, _, err := c.git.Issues.UpdateIssue(projectID, issueID, opts)
	if err != nil {
		return nil, err
	}
	return issue, nil
}

// ListProjectIssues retrieves all issues for the specified project.
func (c *Client) ListProjectIssues(projectID any) ([]*Issue, error) {
	var all []*Issue
	opts := &gitlab_client.ListProjectIssuesOptions{ListOptions: gitlab_client.ListOptions{PerPage: 100}}
	var page []gitlab_client.RequestOptionFunc
	for {
		issues, resp, err := c.git.Issues.ListProjectIssues(projectID, opts, page...)
		if err != nil {
			return nil, err
		}
		all = append(all, issues...)
		next, ok := gitlab_client.WithNext(resp)
		if !ok {
			return all, nil
		}
		page = []gitlab_client.RequestOptionFunc{next}
	}
}

// IssueStateChangedAfter reports whether the issue was closed or reopened in
// GitLab later than at.
func (c *Client) IssueStateChangedAfter(projectID any, issueID int64, at time.Time) (bool, error) {
	opts := &gitlab_client.ListStateEventsOptions{ListOptions: gitlab_client.ListOptions{PerPage: 100}}
	var page []gitlab_client.RequestOptionFunc
	for {
		events, resp, err := c.git.ResourceStateEvents.ListIssueStateEvents(projectID, issueID, opts, page...)
		if err != nil {
			return false, err
		}
		for _, event := range events {
			// GitLab stores event times with less precision than it is given.
			if event.CreatedAt != nil && event.CreatedAt.After(at.Add(2*time.Second)) {
				return true, nil
			}
		}
		next, ok := gitlab_client.WithNext(resp)
		if !ok {
			return false, nil
		}
		page = []gitlab_client.RequestOptionFunc{next}
	}
}
