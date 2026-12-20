package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newRequest is httptest.NewRequest for the address the wizard listens on.
func newRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "127.0.0.1:8080"
	return r
}

func TestGuardRefusesOtherWebsites(t *testing.T) {
	srv, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, method, host string
		headers            map[string]string
		refused            bool
	}{
		{"no browser headers", "POST", "127.0.0.1:8080", nil, false},
		{"own page", "POST", "localhost:8080", map[string]string{"Origin": "http://localhost:8080", "Sec-Fetch-Site": "same-origin"}, false},
		{"own page on IPv6", "POST", "[::1]:8080", map[string]string{"Origin": "http://[::1]:8080"}, false},
		{"other website", "POST", "127.0.0.1:8080", map[string]string{"Origin": "https://evil.example"}, true},
		{"other local port", "POST", "127.0.0.1:8080", map[string]string{"Origin": "http://127.0.0.1:9999"}, true},
		{"opaque origin", "POST", "127.0.0.1:8080", map[string]string{"Origin": "null"}, true},
		{"cross-site without origin", "POST", "127.0.0.1:8080", map[string]string{"Sec-Fetch-Site": "cross-site"}, true},
		{"rebound host reading", "GET", "evil.example:8080", nil, true},
		{"rebound host writing", "POST", "evil.example:8080", map[string]string{"Origin": "http://evil.example:8080"}, true},
		{"plain read", "GET", "127.0.0.1:8080", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "/api/migrate/execute?project=nope"
			if tc.method == "GET" {
				path = "/api/projects"
			}
			req := httptest.NewRequest(tc.method, path, nil)
			req.Host = tc.host
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if refused := rec.Code == http.StatusForbidden; refused != tc.refused {
				t.Fatalf("status %d, want refused=%v", rec.Code, tc.refused)
			}
		})
	}
}
