package server

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// currentStepScript loads app.js with just enough of a page to define its
// functions, then prints the step each project context on stdin opens on.
const currentStepScript = `
const fs = require("fs"), vm = require("vm");
const page = {addEventListener() {}};
const ctx = vm.createContext({document: page, window: page, location: {href: "", hash: ""}});
vm.runInContext(fs.readFileSync("web/static/app.js", "utf8"), ctx);
ctx.cases = JSON.parse(fs.readFileSync(0, "utf8"));
console.log(vm.runInContext("JSON.stringify(cases.map(c => STEPS[currentStep(c).step].id))", ctx));
`

func TestCurrentStep(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	const (
		mapped     = `{"exists": true, "users": [{"resolved": true}]}`
		unresolved = `{"exists": true, "users": [{"resolved": true}, {"resolved": false}]}`
		newAuthors = `{"exists": true, "users": [{"resolved": false}], "newAuthors": 1}`

		noPreflight = `{"exists": false}`
		ready       = `{"exists": true, "verdict": "READY"}`
		warnings    = `{"exists": true, "verdict": "READY WITH WARNINGS"}`
		notReady    = `{"exists": true, "verdict": "NOT READY"}`
		outdated    = `{"exists": true, "verdict": "OUTDATED"}`

		noRun       = `{"Status": "pending", "Phases": {}}`
		planned     = `{"Status": "completed", "DryRun": true, "Phases": {"issues": {}}}`
		planFailed  = `{"Status": "failed", "DryRun": true, "Phases": {"issues": {}}}`
		interrupted = `{"Status": "running", "Phases": {"issues": {}}}`
		withErrors  = `{"Status": "failed", "Phases": {"issues": {}}}`
		executed    = `{"Status": "completed", "Phases": {"issues": {}}}`

		noJob = `{}`
	)
	tests := []struct {
		name, users, preflight, status, job, validation, want string
	}{
		{"fresh mapping", unresolved, noPreflight, noRun, noJob, "", "identities"},
		{"all mapped", mapped, noPreflight, noRun, noJob, "", "preflight"},
		{"unresolved, preflight warned", unresolved, warnings, noRun, noJob, "", "preflight"},
		{"unresolved, preflight failed", unresolved, notReady, noRun, noJob, "", "preflight"},
		{"unresolved, preflight outdated", unresolved, outdated, noRun, noJob, "", "preflight"},
		{"unresolved, dry-run done", unresolved, warnings, planned, noJob, "", "execute"},
		{"unresolved, dry-run failed", unresolved, warnings, planFailed, noJob, "", "dryrun"},
		{"unresolved, dry-run running", unresolved, warnings, noRun, `{"kind": "dry-run", "status": "running"}`, "", "dryrun"},
		{"unresolved, execute interrupted", unresolved, warnings, interrupted, noJob, "", "execute"},
		{"unresolved, execute running", unresolved, warnings, interrupted, `{"kind": "execute", "status": "running"}`, "", "execute"},
		{"unresolved, execute with errors", unresolved, warnings, withErrors, noJob, "", "execute"},
		{"unresolved, executed", unresolved, warnings, executed, noJob, "", "finish"},
		{"unresolved, validated", unresolved, warnings, executed, noJob, "PASS WITH WARNINGS", "finish"},
		{"unresolved, validation failed", unresolved, warnings, executed, noJob, "FAIL", "finish"},
		{"all mapped, execute interrupted", mapped, ready, interrupted, noJob, "", "execute"},
		{"all mapped, validated", mapped, ready, executed, noJob, "PASS", "finish"},
		{"new authors after validation", newAuthors, warnings, executed, noJob, "PASS", "identities"},
		{"preflight failed after execute", unresolved, notReady, executed, noJob, "", "preflight"},
	}

	var contexts []map[string]any
	for _, tt := range tests {
		contexts = append(contexts, map[string]any{
			"project":   "demo",
			"projects":  []Project{{Name: "demo", HasExport: true, HasValidation: tt.validation != "", ValidationVerdict: tt.validation}},
			"conn":      map[string]string{"tracBaseUrl": "http://trac", "gitlabUrl": "http://gitlab", "gitlabProject": "a/b"},
			"tested":    map[string]bool{"trac": true, "gitlab": true},
			"users":     json.RawMessage(tt.users),
			"preflight": json.RawMessage(tt.preflight),
			"status":    json.RawMessage(tt.status),
			"job":       json.RawMessage(tt.job),
		})
	}
	input, err := json.Marshal(contexts)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", currentStepScript)
	cmd.Stdin = strings.NewReader(string(input))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(tests) {
		t.Fatalf("unexpected output %q (%v)", out, err)
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got[i] != tt.want {
				t.Errorf("opens on %q, want %q", got[i], tt.want)
			}
		})
	}
}
