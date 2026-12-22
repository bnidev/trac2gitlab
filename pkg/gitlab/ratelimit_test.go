package gitlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// limitedGitLab refuses requests with 429 and the given headers while refuse
// says so, and keeps the body of every request.
type limitedGitLab struct {
	client *Client
	refuse int // how many more requests to refuse
	header map[string]string
	bodies []string
	waits  []time.Duration
	texts  []string
}

func newLimitedGitLab(t *testing.T, showWaits bool) *limitedGitLab {
	t.Helper()
	f := &limitedGitLab{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.bodies = append(f.bodies, string(body))
		w.Header().Set("Content-Type", "application/json")
		if f.refuse > 0 {
			f.refuse--
			for k, v := range f.header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":{"error":"This endpoint has been requested too many times. Try again later."}}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":1}`)
	}))
	t.Cleanup(srv.Close)

	old := sleep
	sleep = func(_ context.Context, d time.Duration) error { f.waits = append(f.waits, d); return nil }
	t.Cleanup(func() { sleep = old })

	cfg := &config.Config{}
	cfg.GitLab.BaseURL, cfg.GitLab.APIPath, cfg.GitLab.Token = srv.URL, "/api/v4", "x"
	if showWaits {
		cfg.OnLimitWait = func(text string, _ time.Duration) { f.texts = append(f.texts, text) }
	}
	client, err := NewGitLabClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.client = client
	return f
}

func (f *limitedGitLab) comment() error {
	body := "a comment"
	_, err := f.client.CreateIssueNote(1, 1, &CreateIssueNoteOptions{Body: &body})
	return err
}

var notesLimit = map[string]string{"Retry-After": "60", "Ratelimit-Name": "notes_create"}

func TestRequestWaitsForLimit(t *testing.T) {
	in := func(d time.Duration) time.Time { return time.Now().Add(d) }
	for _, tc := range []struct {
		name   string
		header map[string]string
		refuse int
		want   time.Duration // each wait
	}{
		{"comment limit", notesLimit, 1, time.Minute},
		{"limit still used up", notesLimit, maxLimitWaits, time.Minute},
		{"date", map[string]string{"Retry-After": in(time.Minute).UTC().Format(http.TimeFormat)}, 1, time.Minute},
		{"date in the past", map[string]string{"Retry-After": in(-time.Minute).UTC().Format(http.TimeFormat)}, 1, time.Second},
		{"general limit", map[string]string{"Retry-After": "40", "Ratelimit-Reset": strconv.FormatInt(in(40*time.Second).Unix(), 10)}, 1, 40 * time.Second},
		{"reset only", map[string]string{"Ratelimit-Reset": strconv.FormatInt(in(40*time.Second).Unix(), 10)}, 1, 40 * time.Second},
		{"full hour", map[string]string{"Retry-After": "3600"}, 1, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLimitedGitLab(t, true)
			f.refuse, f.header = tc.refuse, tc.header
			if err := f.comment(); err != nil {
				t.Fatal(err)
			}
			if len(f.waits) != tc.refuse || len(f.texts) != tc.refuse || len(f.bodies) != tc.refuse+1 {
				t.Fatalf("%d waits, %d reported, %d requests, want %d waits", len(f.waits), len(f.texts), len(f.bodies), tc.refuse)
			}
			for _, d := range f.waits {
				if (d - tc.want).Abs() > 2*time.Second { // dates have whole seconds
					t.Errorf("waited %s, want %s", d, tc.want)
				}
			}
			if len(slices.Compact(f.bodies)) != 1 || !strings.Contains(f.bodies[0], "a comment") {
				t.Errorf("bodies differ: %q", f.bodies)
			}
		})
	}
}

func TestUploadIsSentAgainCompletely(t *testing.T) {
	f := newLimitedGitLab(t, true)
	f.refuse, f.header = 1, notesLimit
	content := strings.Repeat("0123456789", 100_000)
	if _, err := f.client.UploadProjectMarkdown(1, strings.NewReader(content), "a.txt"); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies) != 2 || f.bodies[0] != f.bodies[1] || !strings.Contains(f.bodies[1], content) {
		t.Fatalf("%d requests; the second one is not the same upload", len(f.bodies))
	}
}

// A limit that never ends must cost one request its waits, not every object.
func TestLimitThatDoesNotEnd(t *testing.T) {
	f := newLimitedGitLab(t, true)
	f.refuse, f.header = 1000, notesLimit
	for range 3 {
		err := f.comment()
		if err == nil || !strings.Contains(err.Error(), "GitLab limits requests (notes_create)") {
			t.Fatalf("error %v does not name the limit", err)
		}
	}
	if len(f.waits) != maxLimitWaits || len(f.bodies) != maxLimitWaits+3 {
		t.Fatalf("%d waits and %d requests, want %d and %d", len(f.waits), len(f.bodies), maxLimitWaits, maxLimitWaits+3)
	}
	// Once a request gets through, the next limit is waited for again.
	f.refuse = 0
	if err := f.comment(); err != nil {
		t.Fatal(err)
	}
	f.refuse = 1
	if err := f.comment(); err != nil {
		t.Fatal(err)
	}
}

func TestLimitIsNotWaitedFor(t *testing.T) {
	for _, tc := range []struct {
		name       string
		showWaits  bool
		retryAfter string
	}{
		{"longer than an hour", true, "3601"},
		{"huge", true, "99999999999999"},
		{"waits are not shown", false, "60"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLimitedGitLab(t, tc.showWaits)
			f.refuse, f.header = 1, map[string]string{"Retry-After": tc.retryAfter}
			if err := f.comment(); err == nil {
				t.Fatal("expected an error")
			}
			if len(f.waits) != 0 || len(f.bodies) != 1 {
				t.Fatalf("%d waits, %d requests, want 0 and 1", len(f.waits), len(f.bodies))
			}
		})
	}
}

func TestLimitWaitEndsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	rt := &limitTransport{base: http.DefaultTransport, onWait: func(string, time.Duration) { cancel() }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := rt.RoundTrip(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Fatalf("got %v after %s, want a canceled wait", err, time.Since(start))
	}
}
