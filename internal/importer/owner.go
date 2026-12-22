package importer

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// Owner is the person who owns the ticket, or "" when nobody does. Trac stores
// "< default >" when the component's owner was never filled in.
func (r IssueRaw) Owner() string {
	return identity.TracOwner(r.Attributes.Owner)
}

// OwnerNote is the line that names a ticket owner who is not the assignee.
func OwnerNote(owner string) string {
	return fmt.Sprintf("_Originally owned by %s_", owner)
}

// withOwnerFooter names the owner below the text, under the same rule as the
// author footer when there is one.
func withOwnerFooter(description, owner string) string {
	if strings.Contains(description, OwnerNote(owner)) {
		return description
	}
	rule := "\n\n---\n"
	if strings.Contains(description, rule+"_Originally by ") {
		rule = "\n\n"
	}
	return strings.TrimRight(description, "\n") + rule + OwnerNote(owner)
}

// IsAssigned reports whether the user is an assignee of the issue.
func IsAssigned(issue *gitlab.Issue, userID int64) bool {
	return slices.ContainsFunc(issue.Assignees, func(a *gitlab.IssueAssignee) bool { return a.ID == userID })
}

// ownerAssigner makes ticket owners the assignees of their issues. GitLab only
// takes a user who can read the project. It leaves out anybody else and still
// answers with success, so only the returned issue says whether it worked.
type ownerAssigner struct {
	enabled   bool // import_options.assign_owners
	client    *gitlab.Client
	projectID any
	users     *identity.Mapping
	resolver  *identity.Resolver
	refused   map[int64]bool // users GitLab left out in this run
}

// userID returns the GitLab user to assign, or 0 when assigning is off, the
// owner is not mapped or GitLab already left them out.
func (o *ownerAssigner) userID(owner string) (int64, error) {
	if !o.enabled || owner == "" || o.users == nil {
		return 0, nil
	}
	id, err := ResolveAuthor(o.users, o.resolver, owner)
	if err != nil || o.refused[id] {
		return 0, err
	}
	return id, nil
}

// accepted checks GitLab's answer to an assignment.
func (o *ownerAssigner) accepted(issue *gitlab.Issue, owner string, userID int64) bool {
	if IsAssigned(issue, userID) {
		return true
	}
	slog.Warn("GitLab did not accept the Trac owner as assignee, probably because they cannot read the project; the owner is named in the issue text", "ID", issue.IID, "owner", owner)
	o.refused[userID] = true
	return false
}

// assignExisting assigns the owner of an issue that is already in GitLab, and
// reports whether the text has to name the owner instead. It never undoes an
// assignment somebody made or removed in GitLab.
func (o *ownerAssigner) assignExisting(issue *gitlab.Issue, flat *IssueFlat, dryRun bool) (inText bool, err error) {
	if flat.Owner == "" {
		return false, nil
	}
	userID, err := o.userID(flat.Owner)
	if err != nil {
		return false, fmt.Errorf("owner of issue %d: %w", flat.ID, err)
	}
	if userID != 0 && IsAssigned(issue, userID) {
		return false, nil
	}
	if user, ok := o.lookup(flat.Owner); ok {
		notes, err := o.client.ListIssueNotes(o.projectID, flat.ID)
		if err != nil {
			return false, fmt.Errorf("read the assignment history of issue %d: %w", flat.ID, err)
		}
		if wasAssigned(notes, user.GitLab) {
			return false, nil
		}
	}
	if userID == 0 || len(issue.Assignees) > 0 {
		return true, nil
	}
	if dryRun {
		slog.Info("dry-run: would assign the issue to its Trac owner", "ID", flat.ID, "owner", flat.Owner)
		return strings.Contains(issue.Description, OwnerNote(flat.Owner)), nil
	}
	updated, err := o.client.UpdateIssue(o.projectID, flat.ID, &gitlab.UpdateIssueOptions{
		AssigneeIDs: &[]int64{userID},
		UpdatedAt:   flat.UpdatedAt,
	})
	if err != nil {
		return false, fmt.Errorf("assign issue %d to its Trac owner: %w", flat.ID, err)
	}
	return !o.accepted(updated, flat.Owner, userID), nil
}

func (o *ownerAssigner) lookup(owner string) (identity.User, bool) {
	if o.users == nil {
		return identity.User{}, false
	}
	user, ok := o.users.Resolve(owner)
	return user, ok && user.Resolved()
}

// wasAssigned reports whether GitLab's system notes, such as "assigned to @ann
// and unassigned @bob", name the user.
func wasAssigned(notes []*gitlab.Note, username string) bool {
	for _, note := range notes {
		body := strings.ToLower(note.Body)
		if !note.System || (!strings.HasPrefix(body, "assigned to ") && !strings.HasPrefix(body, "unassigned ")) {
			continue
		}
		names := strings.FieldsFunc(body, func(r rune) bool { return r == ' ' || r == ',' })
		if slices.Contains(names, "@"+strings.ToLower(strings.TrimSpace(username))) {
			return true
		}
	}
	return false
}
