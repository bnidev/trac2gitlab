package gitlab

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	// maxLimitWaits is how often one request waits for GitLab's limit. One wait
	// is enough unless other clients of the same user use up the limit again.
	maxLimitWaits = 5
	// maxLimitWait is how long one request waits in total. An hour is GitLab's
	// default period for its general API limits, so a real wait can be that long.
	maxLimitWait = time.Hour
	// quickLimitWait is the total when the caller does not show waits.
	quickLimitWait = 10 * time.Second
)

// sleep waits for d or until ctx ends. Tests replace it.
var sleep = func(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// limitTransport sends a request again when GitLab refused it with 429, after
// the time GitLab asks for. A refused request did nothing, so this is safe for
// creates too. The library cannot do it: it does not read Retry-After, which is
// all that GitLab sends for limits such as notes_create.
//
// It sits above the transport with the timeouts, so a wait does not count
// towards them.
type limitTransport struct {
	base   http.RoundTripper
	onWait func(text string, wait time.Duration) // nil: wait only quickLimitWait

	mu sync.Mutex
	// gaveUp holds the methods whose last request was still refused after all
	// waits. The next ones do not wait, or every object of a run would wait
	// that long. A request that gets through clears it.
	gaveUp map[string]bool
}

func (t *limitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	budget := maxLimitWait
	if t.onWait == nil {
		budget = quickLimitWait
	}
	var waited time.Duration
	for waits := 0; ; waits++ {
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			t.setGaveUp(req.Method, false)
			return resp, nil
		}
		wait, ok := limitWait(resp.Header, time.Now())
		if !ok || (req.Body != nil && req.GetBody == nil) {
			return resp, nil // the library tries again a few times
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		limit := "GitLab limits requests"
		if name := resp.Header.Get("Ratelimit-Name"); name != "" {
			limit += " (" + name + ")"
		}
		if waits == maxLimitWaits || waited+wait > budget || t.hasGivenUp(req.Method) {
			t.setGaveUp(req.Method, true)
			// An error, not the response: the library would try that again.
			return nil, fmt.Errorf("%s and asks to wait %s; waited %s so far, try again later", limit, wait, waited)
		}
		if t.onWait != nil {
			t.onWait(fmt.Sprintf("%s: waiting %s, then going on", limit, wait), wait)
		}
		if err := sleep(req.Context(), wait); err != nil {
			return nil, err
		}
		waited += wait

		again := req.Clone(req.Context())
		if req.GetBody != nil {
			if again.Body, err = req.GetBody(); err != nil {
				return nil, err
			}
		}
		req = again
	}
}

func (t *limitTransport) hasGivenUp(method string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.gaveUp[method]
}

func (t *limitTransport) setGaveUp(method string, v bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gaveUp == nil {
		t.gaveUp = map[string]bool{}
	}
	t.gaveUp[method] = v
}

// limitWait reads how long GitLab asks to wait, at least a second. Retry-After
// is a number of seconds or a date. Ratelimit-Reset is a Unix time.
func limitWait(h http.Header, now time.Time) (time.Duration, bool) {
	var wait time.Duration
	retryAfter := h.Get("Retry-After")
	if seconds, err := strconv.ParseInt(retryAfter, 10, 64); err == nil && seconds >= 0 {
		wait = time.Duration(min(seconds, 1_000_000)) * time.Second // no overflow
	} else if date, err := http.ParseTime(retryAfter); err == nil {
		wait = date.Sub(now)
	} else if reset, err := strconv.ParseInt(h.Get("Ratelimit-Reset"), 10, 64); err == nil && reset > 0 {
		wait = time.Unix(reset, 0).Sub(now)
	} else {
		return 0, false
	}
	return max(wait.Round(time.Second), time.Second), true
}
