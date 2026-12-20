package httpx

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testLimits = Limits{
	Connect:        time.Second,
	ResponseHeader: 200 * time.Millisecond,
	Stall:          200 * time.Millisecond,
}

// hangServer accepts requests and never answers until the test ends.
func hangServer(t *testing.T, afterHeader bool) *httptest.Server {
	t.Helper()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if afterHeader {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("partial"))
			w.(http.Flusher).Flush()
		}
		select {
		case <-done:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(done); srv.Close() })
	return srv
}

func TestTransportFailsHungServer(t *testing.T) {
	tests := []struct {
		name        string
		afterHeader bool
	}{
		{"no response headers", false},
		{"body stops", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := hangServer(t, tt.afterHeader)
			client := &http.Client{Transport: NewTransport(testLimits)}
			host := strings.TrimPrefix(srv.URL, "http://")

			start := time.Now()
			err := func() error {
				resp, err := client.Get(srv.URL + "/xmlrpc")
				if err != nil {
					return err
				}
				defer func() { _ = resp.Body.Close() }()
				_, err = io.ReadAll(resp.Body)
				return err
			}()
			elapsed := time.Since(start)

			if err == nil {
				t.Fatal("expected an error from a hung server")
			}
			t.Logf("error: %v", err)
			if !strings.Contains(err.Error(), host) {
				t.Errorf("error %q does not name the server %s", err, host)
			}
			if elapsed > 2*time.Second {
				t.Errorf("took %s, want about %s", elapsed, testLimits.Stall)
			}
		})
	}
}

func TestTransportAllowsSlowSteadyBody(t *testing.T) {
	const chunks = 10
	chunk := bytes.Repeat([]byte("x"), 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		for range chunks {
			_, _ = w.Write(chunk)
			w.(http.Flusher).Flush()
			time.Sleep(testLimits.Stall / 2)
		}
	}))
	defer srv.Close()

	client := &http.Client{Transport: NewTransport(testLimits)}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		t.Fatalf("slow but steady body failed after %d bytes: %v", n, err)
	}
	// The whole transfer takes longer than every limit, so no total deadline applies.
	if want := int64(chunks * len(chunk)); n != want {
		t.Fatalf("read %d bytes, want %d", n, want)
	}
}

func TestTransportAllowsSlowSteadyUpload(t *testing.T) {
	const chunks = 10
	chunk := bytes.Repeat([]byte("y"), 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	pr, pw := io.Pipe()
	go func() {
		for range chunks {
			_, _ = pw.Write(chunk)
			time.Sleep(testLimits.Stall / 2)
		}
		_ = pw.Close()
	}()

	client := &http.Client{Transport: NewTransport(testLimits)}
	resp, err := client.Post(srv.URL, "application/octet-stream", pr)
	if err != nil {
		t.Fatalf("slow but steady upload failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
