package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTracAuthHintNamesTheRightLogin checks that a Trac 401 points to the
// login that was actually sent: the htaccess login when one is set, both
// logins otherwise.
func TestTracAuthHintNamesTheRightLogin(t *testing.T) {
	trac := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer trac.Close()

	cases := []struct {
		name    string
		env     string
		want    []string
		wantNot []string
	}{
		{
			name:    "htaccess login set",
			env:     "TRAC_USER=u\nTRAC_PASSWORD=p\nTRAC_HTACCESS_USER=gu\nTRAC_HTACCESS_PASSWORD=gp\n",
			want:    []string{"htaccess user", "htaccess password", "TRAC_HTACCESS_USER"},
			wantNot: []string{"TRAC_USER", "Username"},
		},
		{
			name: "no htaccess login",
			env:  "TRAC_USER=u\nTRAC_PASSWORD=p\n",
			want: []string{"Username", "Password", "TRAC_USER", "htaccess user", "TRAC_HTACCESS_USER"},
		},
		{
			name: "no login at all",
			env:  "",
			want: []string{"Username", "Password", "TRAC_USER", "htaccess user", "TRAC_HTACCESS_USER"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "demo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			cfg := "trac:\n  base_url: " + trac.URL + "\n  rpc_path: /xmlrpc\ngitlab:\n  base_url: https://gitlab.invalid\n  project: g/p\n"
			if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(cfg), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(tc.env), 0600); err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{"TRAC_USER", "TRAC_PASSWORD", "TRAC_HTACCESS_USER", "TRAC_HTACCESS_PASSWORD"} {
				t.Setenv(k, "") // restores the value afterwards
				_ = os.Unsetenv(k)
			}
			srv, err := New(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newRequest("POST", "/api/test/trac?project=demo", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			var res struct {
				OK      bool   `json:"ok"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if res.OK {
				t.Fatalf("401 reported ok: %q", res.Message)
			}
			for _, w := range tc.want {
				if !strings.Contains(res.Message, w) {
					t.Errorf("message %q lacks %q", res.Message, w)
				}
			}
			for _, w := range tc.wantNot {
				if strings.Contains(res.Message, w) {
					t.Errorf("message %q should not contain %q", res.Message, w)
				}
			}
		})
	}
}

// TestTracNotFoundHintNamesPathAndPlugin checks that a 404 from the RPC path
// says what usually causes it: a wrong path, or no XML-RPC plugin for this
// Trac version.
func TestTracNotFoundHintNamesPathAndPlugin(t *testing.T) {
	trac := httptest.NewServer(http.NotFoundHandler())
	defer trac.Close()

	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := "trac:\n  base_url: " + trac.URL + "\n  rpc_path: /xmlrpc\ngitlab:\n  base_url: https://gitlab.invalid\n  project: g/p\n"
	if err := os.WriteFile(filepath.Join(dir, "migration.yaml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	srv, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newRequest("POST", "/api/test/trac?project=demo", nil))
	var res struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if res.OK {
		t.Fatalf("404 reported ok: %q", res.Message)
	}
	for _, w := range []string{"404", "RPC path", "XML-RPC plugin", "trac-hacks"} {
		if !strings.Contains(res.Message, w) {
			t.Errorf("message %q lacks %q", res.Message, w)
		}
	}
}
