package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestWarnUnresolvedPatch(t *testing.T) {
	var buf bytes.Buffer
	warnUnresolvedPatch(&buf, nil)
	if buf.Len() != 0 {
		t.Fatalf("nothing unresolved must print nothing, got %q", buf.String())
	}

	warnUnresolvedPatch(&buf, []string{"note #3 (a@x.test)", "issue #5 (b@x.test)"})
	out := buf.String()
	for _, want := range []string{"2 unresolved", "note #3 (a@x.test)", "issue #5 (b@x.test)", "Originally by"} {
		if !strings.Contains(out, want) {
			t.Errorf("warning %q lacks %q", out, want)
		}
	}
}
