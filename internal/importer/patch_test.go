package importer

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRenderAuthorPatch(t *testing.T) {
	rows := []AuthorPatchRow{
		{Kind: "issue", IID: 1, AuthorID: 7},
		{Kind: "note", NoteID: 42, AuthorID: 7},
	}
	script := RenderAuthorPatch(rows, 34, false)
	for _, want := range []string{`DRY_RUN = true`, `PROJECT_ID = 34`, `"iid":1`, `"note_id":42`, `"author_id":7`, `update_column(:author_id`} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q\n%s", want, script)
		}
	}

	applied := RenderAuthorPatch(rows, 34, true)
	if !strings.Contains(applied, `DRY_RUN = false`) {
		t.Errorf("apply script should set DRY_RUN = false")
	}
}

// Without rows the script must hold a list: null has no each in Ruby.
func TestRenderAuthorPatchWithoutRows(t *testing.T) {
	for name, rows := range map[string][]AuthorPatchRow{"nil": nil, "empty": {}} {
		if script := RenderAuthorPatch(rows, 34, false); !strings.Contains(script, `ROWS = JSON.parse(%q([]))`) {
			t.Errorf("%s rows: script has no empty list\n%s", name, script)
		}
	}
}

func TestRenderShell(t *testing.T) {
	docker := RenderShell("puts 1", "gitlab", false)
	for _, want := range []string{"docker exec -i gitlab bash -s", "gitlab-rails runner - <<'RUBY'"} {
		if !strings.Contains(docker, want) {
			t.Errorf("docker shell missing %q\n%s", want, docker)
		}
	}

	omnibus := RenderShell("puts 1", "", true)
	if strings.Contains(omnibus, "docker exec") {
		t.Errorf("omnibus shell should not use docker exec\n%s", omnibus)
	}
	if !strings.Contains(omnibus, "gitlab-rails runner") {
		t.Errorf("omnibus shell missing runner\n%s", omnibus)
	}
}

// fakeRails stands in for gitlab-rails. It waits until RUNNERS runners have
// started, as a real one needs many seconds to load Rails, and only then reads
// the code. It prints the code it would run and exits with RUNNER_EXIT.
const fakeRails = `#!/bin/bash
[ "$1" = runner ] || exit 90
touch "$STARTED/$$"
for _ in $(seq 500); do
  [ "$(ls "$STARTED" | wc -l)" -ge "$RUNNERS" ] && break
  sleep 0.01
done
if [ "$2" = - ]; then cat; else cat "$2"; fi || exit 91
exit "$RUNNER_EXIT"
`

// fakeDocker runs the command of "docker exec -i gitlab <command>" locally.
const fakeDocker = `#!/bin/bash
[ "$1 $2 $3" = "exec -i gitlab" ] || exit 92
shift 3
exec "$@"
`

// TestRenderShellRuns runs the rendered blocks with fake commands. Blocks that
// run at the same time must each run their own code: a dry run must never pick up
// the code of an apply.
func TestRenderShellRuns(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	bin := t.TempDir()
	for name, body := range map[string]string{"gitlab-rails": fakeRails, "docker": fakeDocker} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var many []AuthorPatchRow
	for i := range int64(5000) {
		many = append(many, AuthorPatchRow{Kind: "note", NoteID: 100000 + i, AuthorID: 7})
	}
	few := []AuthorPatchRow{{Kind: "issue", IID: 1, AuthorID: 7}}

	for _, tc := range []struct {
		name  string
		codes []string
		exit  int
	}{
		{"one", []string{RenderAuthorPatch(few, 1, false)}, 0},
		{"thousands of rows", []string{RenderAuthorPatch(many, 1, false)}, 0},
		{"two projects at once", []string{RenderAuthorPatch(few, 1, false), RenderAuthorPatch(few, 2, false)}, 0},
		{"dry run and apply at once", []string{RenderAuthorPatch(many, 1, false), RenderAuthorPatch(many, 1, true)}, 0},
		{"runner fails", []string{RenderAuthorPatch(few, 1, true)}, 3},
	} {
		for _, omnibus := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/omnibus=%v", tc.name, omnibus), func(t *testing.T) {
				env := append(os.Environ(),
					"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
					"STARTED="+t.TempDir(),
					fmt.Sprintf("RUNNERS=%d", len(tc.codes)),
					fmt.Sprintf("RUNNER_EXIT=%d", tc.exit))
				var wg sync.WaitGroup
				for i, code := range tc.codes {
					wg.Add(1)
					go func() {
						defer wg.Done()
						cmd := exec.Command(bash)
						cmd.Env = env
						cmd.Stdin = strings.NewReader(RenderShell(code, "gitlab", omnibus))
						var stdout, stderr bytes.Buffer
						cmd.Stdout, cmd.Stderr = &stdout, &stderr
						_ = cmd.Run()
						if got := cmd.ProcessState.ExitCode(); got != tc.exit {
							t.Errorf("block %d: exit status %d, want %d\n%s", i, got, tc.exit, stderr.String())
						}
						if strings.TrimSpace(stdout.String()) != strings.TrimSpace(code) {
							t.Errorf("block %d did not run its own code, but:\n%.200s", i, stdout.String())
						}
					}()
				}
				wg.Wait()
			})
		}
	}
}
