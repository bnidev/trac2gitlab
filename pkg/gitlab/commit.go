package gitlab

import (
	"errors"
	"sync"
)

// MissingCommits returns those of the commits that the project does not have, in
// the same order. An error means that GitLab did not answer for at least one.
func (c *Client) MissingCommits(projectID any, shas []string) ([]string, error) {
	const workers = 10
	errs := make([]error, len(shas))
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < len(shas); i += workers {
				_, _, errs[i] = c.git.Commits.GetCommit(projectID, shas[i], nil)
				if errs[i] != nil && !errors.Is(errs[i], ErrNotFound) {
					return
				}
			}
		}()
	}
	wg.Wait()
	var missing []string
	for i, err := range errs {
		switch {
		case errors.Is(err, ErrNotFound):
			missing = append(missing, shas[i])
		case err != nil:
			return nil, err
		}
	}
	return missing, nil
}
