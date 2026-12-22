package identity

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// Resolver resolves GitLab usernames to numeric user IDs.
// It prefers project members so it works with a project Owner token.
type Resolver struct {
	client    *gitlab.Client
	projectID any

	mu         sync.Mutex
	members    map[string]int64
	membersErr error
	loaded     bool
	failed     map[string]error // by username
}

// NewResolver returns a resolver for one phase of a run. It remembers every
// answer, also a failed lookup, so GitLab is asked only once for an author with
// thousands of comments. The next phase or run makes a new resolver and asks again.
func NewResolver(client *gitlab.Client, projectID any) *Resolver {
	return &Resolver{client: client, projectID: projectID, failed: map[string]error{}}
}

// Resolve returns the GitLab user ID for username. An error wrapping
// gitlab.ErrUserNotFound means GitLab has no such user; any other error means
// the lookup itself failed.
func (r *Resolver) Resolve(username string) (int64, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0, fmt.Errorf("empty gitlab username")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.loadMembers(); err != nil {
		return 0, err
	}
	if id, ok := r.members[strings.ToLower(username)]; ok {
		return id, nil
	}
	if err := r.failed[username]; err != nil {
		return 0, err
	}

	user, err := r.client.GetUserByUsername(username)
	if errors.Is(err, gitlab.ErrUserNotFound) {
		err = fmt.Errorf("gitlab user %q: %w", username, gitlab.ErrUserNotFound)
	}
	if err != nil {
		r.failed[username] = err
		return 0, err
	}
	r.members[strings.ToLower(username)] = user.ID
	return user.ID, nil
}

func (r *Resolver) loadMembers() error {
	if r.loaded {
		return r.membersErr
	}
	r.loaded = true
	members, err := r.client.GetProjectMembers(r.projectID)
	if err != nil {
		r.membersErr = fmt.Errorf("list project members: %w", err)
		return r.membersErr
	}
	r.members = make(map[string]int64, len(members))
	for _, member := range members {
		r.members[strings.ToLower(member.Username)] = member.ID
	}
	return nil
}

// Check looks up the GitLab username of every resolved user. found maps a
// user's key to its GitLab ID; missing lists the users GitLab does not know.
// A lookup that fails for another reason stops the check and is returned
// instead: the mapping is then unverified, which is not the same as wrong.
func (r *Resolver) Check(users []User) (found map[string]int64, missing []User, err error) {
	found = map[string]int64{}
	for _, user := range users {
		if !user.Resolved() {
			continue
		}
		id, err := r.Resolve(user.GitLab)
		if errors.Is(err, gitlab.ErrUserNotFound) {
			missing = append(missing, user)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		found[user.Key] = id
	}
	return found, missing, nil
}
