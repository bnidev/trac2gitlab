package importer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// issueMilestones finds milestones by title and lets issues join closed ones.
// GitLab only accepts open milestones on an issue, so a closed one is opened
// when first needed and closed again by closeAgain. If a run dies in between,
// the milestone phase of the next run closes it.
type issueMilestones struct {
	client    *gitlab.Client
	projectID any
	byTitle   map[string]*gitlab.Milestone
	byID      map[int64]*gitlab.Milestone
	reopened  []*gitlab.Milestone
}

func loadIssueMilestones(client *gitlab.Client, projectID any) (*issueMilestones, error) {
	list, err := client.ListMilestones(projectID)
	if err != nil {
		return nil, fmt.Errorf("list milestones: %w", err)
	}
	m := &issueMilestones{client: client, projectID: projectID,
		byTitle: make(map[string]*gitlab.Milestone), byID: make(map[int64]*gitlab.Milestone)}
	for _, milestone := range list {
		m.byTitle[strings.TrimSpace(milestone.Title)] = milestone
		m.byID[milestone.ID] = milestone
	}
	return m, nil
}

// id returns 0 when the ticket has no milestone or the target does not know it.
func (m *issueMilestones) id(title string) int64 {
	if milestone := m.byTitle[strings.TrimSpace(title)]; milestone != nil {
		return milestone.ID
	}
	return 0
}

// open makes sure an issue can be assigned to the milestone.
func (m *issueMilestones) open(id int64) error {
	milestone := m.byID[id]
	if milestone == nil || milestone.State != "closed" {
		return nil
	}
	if err := m.setState(id, "activate"); err != nil {
		return fmt.Errorf("open milestone %q: %w", milestone.Title, err)
	}
	milestone.State = "active"
	m.reopened = append(m.reopened, milestone)
	return nil
}

func (m *issueMilestones) closeAgain() error {
	var errs []error
	for _, milestone := range m.reopened {
		if err := m.setState(milestone.ID, "close"); err != nil {
			errs = append(errs, fmt.Errorf("close milestone %q again: %w", milestone.Title, err))
			continue
		}
		milestone.State = "closed"
	}
	m.reopened = nil
	return errors.Join(errs...)
}

func (m *issueMilestones) setState(id int64, event string) error {
	_, err := m.client.UpdateMilestone(m.projectID, id, &gitlab.UpdateMilestoneOptions{StateEvent: &event})
	return err
}
