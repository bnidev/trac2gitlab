package discover

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// EmailMatcher finds the GitLab account that owns an email address.
type EmailMatcher interface {
	// Check reports why matching cannot run at all (GitLab unreachable, a
	// token that cannot see email addresses), or nil when it can.
	Check() error
	// UsernameByEmail returns the username whose email is exactly email, or
	// "" when nobody has it.
	UsernameByEmail(email string) (string, error)
}

// MatchEmails proposes a GitLab username for every author whose Trac author
// string carries an email address that exactly one GitLab account owns. An
// author without a hit stays unresolved; nothing is ever matched by name.
// A match is written as a resolved entry flagged confidence "email", so a
// reviewer can tell it from a hand-typed mapping.
//
// It is all or nothing: if matching cannot run or a lookup fails, no author
// is changed.
func MatchEmails(r *Result, m EmailMatcher) error {
	if err := m.Check(); err != nil {
		return err
	}
	found := map[int]string{}
	asked := map[string]string{}
	for i, a := range r.Authors {
		email := extractEmail(a.Name)
		if email == "" {
			continue
		}
		username, done := asked[email]
		if !done {
			var err error
			if username, err = m.UsernameByEmail(email); err != nil {
				return fmt.Errorf("look up %s in GitLab: %w", email, err)
			}
			asked[email] = username
		}
		if username != "" {
			found[i] = username
		}
	}
	for i, username := range found {
		r.Authors[i].GitLab = username
		r.Authors[i].Matched = "email"
	}
	r.EmailMatched = len(found)
	return nil
}

// MatchGitLab runs MatchEmails against the GitLab the project is configured
// for. The CLI and the wizard both call it, so they cannot drift apart.
func MatchGitLab(cfg *config.Config, r *Result) error {
	if cfg.GitLab.Token == "" {
		return errors.New("matching needs a GitLab token (GITLAB_TOKEN in the project's .env)")
	}
	client, err := gitlab.NewGitLabClient(cfg)
	if err != nil {
		return err
	}
	return MatchEmails(r, NewGitLabMatcher(client))
}

// extractEmail returns the lower-cased address in a Trac author string such
// as "Name <name@example.org>" or "name@example.org", or "" when there is none.
func extractEmail(author string) string {
	addr, err := mail.ParseAddress(strings.TrimSpace(author))
	if err != nil {
		return ""
	}
	return strings.ToLower(addr.Address)
}

type gitlabMatcher struct{ client *gitlab.Client }

// NewGitLabMatcher matches emails against the users of a GitLab instance.
func NewGitLabMatcher(client *gitlab.Client) EmailMatcher { return gitlabMatcher{client: client} }

func (g gitlabMatcher) Check() error {
	user, err := g.client.GetCurrentUser()
	if err != nil {
		return fmt.Errorf("cannot reach GitLab: %w", err)
	}
	if !user.IsAdmin {
		return errors.New("the GitLab token does not belong to an instance administrator, so GitLab hides other users' email addresses")
	}
	return nil
}

func (g gitlabMatcher) UsernameByEmail(email string) (string, error) {
	user, err := g.client.GetUserByEmail(email)
	if errors.Is(err, gitlab.ErrUserNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return user.Username, nil
}
