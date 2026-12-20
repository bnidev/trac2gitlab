package discover

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/identity"
)

type fakeMatcher struct {
	byEmail  map[string]string
	notReady error
	failOn   string
	asked    []string
}

func (f *fakeMatcher) Check() error { return f.notReady }

func (f *fakeMatcher) UsernameByEmail(email string) (string, error) {
	f.asked = append(f.asked, email)
	if email == f.failOn {
		return "", errors.New("boom")
	}
	return f.byEmail[email], nil
}

func authorsOf(names ...string) *Result {
	r := &Result{}
	for _, n := range names {
		r.Authors = append(r.Authors, Author{Name: n})
	}
	return r
}

func TestExtractEmail(t *testing.T) {
	for in, want := range map[string]string{
		"diener@x.test":                   "diener@x.test",
		"Benjamin Diener <Diener@X.test>": "diener@x.test",
		"  kamper@x.test ":                "kamper@x.test",
		"trac":                            "",
		"Some One":                        "",
		"":                                "",
	} {
		if got := extractEmail(in); got != want {
			t.Errorf("extractEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchEmailsFillsOnlyExactHits(t *testing.T) {
	r := authorsOf("Benjamin Diener <diener@x.test>", "diener@x.test", "kamper@x.test", "trac")
	m := &fakeMatcher{byEmail: map[string]string{"diener@x.test": "alice"}}
	if err := MatchEmails(r, m); err != nil {
		t.Fatal(err)
	}
	if r.EmailMatched != 2 {
		t.Errorf("EmailMatched = %d, want 2", r.EmailMatched)
	}
	got := map[string]Author{}
	for _, a := range r.Authors {
		got[a.Name] = a
	}
	for _, name := range []string{"Benjamin Diener <diener@x.test>", "diener@x.test"} {
		if a := got[name]; a.GitLab != "alice" || a.Matched != "email" {
			t.Errorf("%s = %+v, want alice matched by email", name, a)
		}
	}
	for _, name := range []string{"kamper@x.test", "trac"} {
		if a := got[name]; a.GitLab != "" || a.Matched != "" {
			t.Errorf("%s must stay unresolved, got %+v", name, a)
		}
	}
	for _, e := range m.asked {
		if e == "" {
			t.Error("an author without an email must not trigger a lookup")
		}
	}
}

func TestMatchEmailsNotReadyChangesNothing(t *testing.T) {
	r := authorsOf("diener@x.test")
	m := &fakeMatcher{notReady: errors.New("not an administrator"), byEmail: map[string]string{"diener@x.test": "alice"}}
	err := MatchEmails(r, m)
	if err == nil || !strings.Contains(err.Error(), "not an administrator") {
		t.Fatalf("err = %v, want the reason", err)
	}
	if len(m.asked) != 0 || r.Authors[0].GitLab != "" || r.EmailMatched != 0 {
		t.Fatalf("a matcher that is not ready must not be asked or change anything: %+v %v", r, m.asked)
	}
}

func TestMatchEmailsLookupFailureIsAllOrNothing(t *testing.T) {
	r := authorsOf("a@x.test", "b@x.test")
	m := &fakeMatcher{byEmail: map[string]string{"a@x.test": "alice", "b@x.test": "bob"}, failOn: "b@x.test"}
	if err := MatchEmails(r, m); err == nil {
		t.Fatal("expected the lookup error")
	}
	for _, a := range r.Authors {
		if a.GitLab != "" {
			t.Fatalf("a failed run must not leave half the matches applied: %+v", r.Authors)
		}
	}
	if r.EmailMatched != 0 {
		t.Fatalf("EmailMatched = %d after failure", r.EmailMatched)
	}
}

func TestWriteUsersWritesMatchesAsResolvedEntries(t *testing.T) {
	r := authorsOf("diener@x.test", "kamper@x.test")
	if err := MatchEmails(r, &fakeMatcher{byEmail: map[string]string{"diener@x.test": "alice"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mappings", "users.yaml")
	if _, err := WriteUsers(path, r); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := identity.Parse(raw)
	if err != nil {
		t.Fatalf("written mapping must parse: %v\n%s", err, raw)
	}
	byKey := map[string]identity.User{}
	for _, u := range m.Users() {
		byKey[u.Key] = u
	}
	diener := byKey["diener@x.test"]
	if !diener.Resolved() || diener.GitLab != "alice" || diener.Confidence != "email" {
		t.Errorf("diener = %+v, want resolved alice with confidence email", diener)
	}
	if strings.Count(string(raw), "action: unresolved") != 1 {
		t.Errorf("only the unmatched author may be marked unresolved:\n%s", raw)
	}
	if kamper := byKey["kamper@x.test"]; kamper.Resolved() || kamper.Confidence != "manual" {
		t.Errorf("kamper = %+v, want unresolved and manual", kamper)
	}
}
