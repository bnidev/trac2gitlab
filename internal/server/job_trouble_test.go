package server

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// jobTroubleScript follows a running job through the answers of each case on
// stdin, one poll per answer, and prints what the page shows after each poll.
// "down" is no answer, "500" an error, "running" the job, "ended" its result,
// "restarted" a new trac2gitlab without the job, "elsewhere" one without the
// project, and "other job" a restarted one that runs an export.
const jobTroubleScript = `
const fs = require("fs"), vm = require("vm");
const cases = JSON.parse(fs.readFileSync(0, "utf8"));
const node = () => {
  const el = {hidden: false, value: "", checked: false, textContent: "", writes: 0, dataset: {}, style: {}, html: "",
    classList: {toggle() {}}, setAttribute() {}, appendChild() {}, addEventListener() {}, querySelector: () => null, querySelectorAll: () => []};
  Object.defineProperty(el, "innerHTML", {get: () => el.html, set: v => { el.html = v; el.writes++; }});
  return el;
};
async function run(c) {
  const els = {}, page = {addEventListener() {}, createElement: node, querySelector: () => null, querySelectorAll: () => [],
    getElementById: id => els[id] ??= node(), activeElement: null};
  let tick, answer, stopped = false;
  const running = {id: c.kind + "-1", kind: c.kind, status: "running", startedAt: "2026-01-01T00:00:00Z", steps: [{name: "issues", status: "running", done: 3, total: 9}]};
  const jobs = {running, ended: {...running, status: "completed"}, "other job": {id: "export-1", kind: "export", status: "running", startedAt: "2026-01-02T00:00:00Z"}};
  const fetch = async url => {
    if (answer === "down") throw new ctx.TypeError("Failed to fetch");
    if (answer === "500") return new Response("boom", {status: 500});
    const back = answer === "restarted" || answer === "other job";
    const body = {
      "/api/job": jobs[answer] || {exists: false},
      "/api/projects": answer === "elsewhere" ? [] : [{name: "a", hasExport: true, exportProblem: back && c.kind === "export" ? "the export was interrupted" : ""}],
      "/api/status": c.kind === "execute" || c.kind === "dry-run" ? {Status: back ? "running" : "completed", DryRun: c.kind === "dry-run", Phases: {issues: {Status: "running"}}} : {Phases: {}},
      "/api/preflight": {exists: true, verdict: "READY"},
      "/api/project/connection": {gitlabProject: "g/one"},
      "/api/users": {exists: true, users: []},
      "/api/wiki": {exclude: [], excludeAuthors: []},
    }[url.split("?")[0]] || {exists: false};
    return new Response(JSON.stringify(body));
  };
  const ctx = vm.createContext({document: page, window: page, location: {href: "", hash: ""}, fetch, Response, URL, console, CSS: {escape: s => s},
    setInterval: f => { tick = f; stopped = false; return 1; }, clearInterval: () => { stopped = true; }, setTimeout() {}, clearTimeout() {}});
  vm.runInContext(fs.readFileSync("web/static/app.js", "utf8"), ctx);
  ctx.first = running;
  ctx.TypeError = vm.runInContext("TypeError", ctx);
  vm.runInContext('renderWiki = () => {}; app.project = "a"; app.step = "execute"; app.projects = [{name: "a"}]; app.preflight = {exists: true, verdict: "READY"}; app.conn = {gitlabProject: "g/one"}; app.job = first; renderJob(); startPolling()', ctx);
  const el = page.getElementById({export: "exportVerdict", "dry-run": "jobStatus", execute: "executeBanner", validate: "valVerdict"}[c.kind]);
  const out = [];
  for (answer of c.answers) {
    if (stopped) { out.push("polling stopped"); continue; }
    const writes = el.writes;
    await tick();
    out.push(el.hidden ? "hidden" : el.writes === writes ? "unchanged" : el.html.replace(/<svg.*?<.svg>/g, "").replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim() + (/ run$/.test(el.className) ? " (spinner)" : ""));
  }
  return out;
}
(async () => { const out = []; for (const c of cases) out.push(await run(c)); console.log(JSON.stringify(out)); })();
`

// TestJobTrouble: a page that follows a job says so when trac2gitlab no longer
// answers, once, and shows the real state when it answers again (#205).
func TestJobTrouble(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const (
		same        = "unchanged"
		unreachable = "Cannot reach trac2gitlab"
		stopped     = "polling stopped"
	)
	type tc struct {
		Name    string   `json:"-"`
		Kind    string   `json:"kind"`
		Answers []string `json:"answers"`
		Want    []string `json:"-"` // the start of what the job's banner or note says after each answer
	}
	tests := []tc{
		{"short failure", "export", []string{"down", "down", "running", "down", "down", "ended"},
			[]string{same, same, "Export running", same, same, "Export completed"}},
		{"announced once", "export", []string{"down", "down", "down", "down", "down"},
			[]string{same, same, unreachable, same, same}},
		{"answers again, job still runs", "execute", []string{"down", "down", "down", "running", "ended"},
			[]string{same, same, unreachable, "Execute running", "Executed"}},
		{"export, restarted", "export", []string{"down", "down", "down", "restarted", "restarted"},
			[]string{same, same, unreachable, "The last export is incomplete", stopped}},
		{"dry-run, restarted", "dry-run", []string{"down", "down", "down", "restarted", "restarted"},
			[]string{same, same, unreachable, "The last dry-run was interrupted", stopped}},
		{"execute, restarted", "execute", []string{"down", "down", "down", "restarted", "restarted"},
			[]string{same, same, unreachable, "Interrupted Execute again to resume", stopped}},
		{"validate, restarted", "validate", []string{"down", "down", "down", "restarted", "restarted"},
			[]string{same, same, unreachable, "This page received no result", stopped}},
		{"restarted between two polls", "execute", []string{"restarted"}, []string{"Interrupted"}},
		{"restarted, another job runs", "dry-run", []string{"other job", "other job"},
			[]string{"The last dry-run was interrupted", same}},
		{"execute, restarted, another job runs", "execute", []string{"other job", "other job"},
			[]string{"Ready to execute", same}},
		{"error answers", "export", []string{"500", "500", "500", "500", "down", "running"},
			[]string{same, same, "Cannot read the state of the export boom.", same, unreachable, "Export running"}},
		{"other projects folder", "execute", []string{"down", "down", "down", "elsewhere", "elsewhere", "restarted"},
			[]string{same, same, unreachable, "Cannot read the state of the import trac2gitlab serve runs, but it has no project a.", same, "Interrupted"}},
	}
	input, err := json.Marshal(tests)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", jobTroubleScript)
	cmd.Stdin = strings.NewReader(string(input))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var got [][]string
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(tests) {
		t.Fatalf("unexpected output %q (%v)", out, err)
	}
	for i, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			matches := func(got, want string) bool {
				return strings.HasPrefix(got, want) && strings.HasSuffix(got, "(spinner)") == strings.HasSuffix(want, " running")
			}
			if !slices.EqualFunc(got[i], tt.Want, matches) {
				t.Errorf("shows\n%s\nwant\n%s", strings.Join(got[i], "\n"), strings.Join(tt.Want, "\n"))
			}
		})
	}
}
