package server

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// wikiSaveScript loads app.js on a stub page and saves wiki exclusions against a
// fake server. Requests listed in held are answered only when the test says so.
const wikiSaveScript = `
const fs = require("fs"), vm = require("vm");
const els = {};
const element = () => ({hidden: true, disabled: false, innerHTML: "", textContent: "", value: "", dataset: {},
  addEventListener() {}, setAttribute() {}, removeAttribute() {}, appendChild() {}, querySelector: () => null,
  classList: {add() {}, remove() {}, toggle() {}}, style: {}});
const page = {addEventListener() {}, getElementById: id => els[id] ||= element(), createElement: element,
  querySelector: () => null, querySelectorAll: () => [], activeElement: null};
let excluded = 0, held = {};
const answers = {
  "/api/wiki/exclusions": () => ({ok: true}),
  "/api/wiki": () => ({exists: true, exclude: excluded ? ["Trac*"] : [], excludeAuthors: [], invalidExclude: [], pages: [], authors: [],
    total: 63, excluded, kept: 63 - excluded}),
  "/api/export/summary": () => ({exists: true, tickets: 1, comments: 2, attachments: 3, wikiPages: 63 - excluded, wikiExcluded: excluded,
    conversion: {warnings: 1, text: (excluded ? 1 : 5) + " conversion warnings", groups: []}}),
  "/api/users": () => ({exists: true, users: [{key: "ann", resolved: true, gitlab: "ann"}], newAuthors: excluded ? 0 : 1}),
};
const fetch = async (url, opts) => {
  const path = url.split("?")[0];
  if (opts?.method === "PUT") excluded = JSON.parse(opts.body).exclude.length ? 60 : 0;
  const body = JSON.stringify(answers[path]());
  if (held[path]) await new Promise(r => held[path].push(r));
  return new Response(body);
};
const ctx = vm.createContext({document: page, window: page, location: {href: "", hash: ""}, fetch, Response, console,
  setTimeout, clearTimeout, CSS: {escape: s => s}});
vm.runInContext(fs.readFileSync("web/static/app.js", "utf8"), ctx);
const run = code => vm.runInContext(code, ctx);
const settle = () => new Promise(r => setTimeout(r, 20));
const save = globs => { ctx.globs = globs; run("app.wiki.draft.exclude = globs; void saveWiki()"); return settle(); };
const shown = () => [els.exportCounts.textContent, /<span>Wiki<\/span><b>(\d+)/.exec(els.sCounts.innerHTML)?.[1],
  els.conversionSummary.textContent, "new authors: " + run("app.users.newAuthors"), els.usersVerdict.innerHTML.includes("new author") ? "banner: new" : "banner: mapped"].join(" | ");
(async () => {
  const out = {};
  run('app.project = "a"; app.projects = []; app.conn = {}; app.status = {}');
  await run("Promise.all([loadWiki(), loadExportCounts(), loadUsers()])");
  out.before = shown();
  await save(["Trac*"]);
  out.saved = shown();
  await save([]);
  out.undone = shown();

  // The answers for the first save arrive after those for the second.
  held = {"/api/export/summary": [], "/api/users": []};
  await save(["Trac*"]);
  const late = Object.values(held).flat();
  held = {};
  await save([]);
  late.forEach(r => r());
  await settle();
  out.lateAnswer = shown();

  // Another project opens while the save runs.
  held = {"/api/wiki/exclusions": []};
  await save(["Trac*"]);
  run('newSession(); app.project = "b"; app.wiki = null; app.users = {newAuthors: 7}; $("exportCounts").textContent = "project b"');
  held["/api/wiki/exclusions"].forEach(r => r());
  held = {};
  await settle();
  out.switched = els.exportCounts.textContent + " | new authors: " + run("app.users.newAuthors");
  console.log(JSON.stringify(out));
})();
`

// Saving exclusions updates every number that leaves out excluded pages.
func TestSaveWikiUpdatesCounts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	cmd := exec.Command(node, "-e", wikiSaveScript)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s%s", err, raw, stderr.String())
	}
	const (
		all  = "Exported: 1 tickets, 2 comments, 3 attachments, 63 wiki pages. | 63 | 5 conversion warnings | new authors: 1 | banner: new"
		some = "Exported: 1 tickets, 2 comments, 3 attachments, 3 wiki pages (60 more excluded). | 3 | 1 conversion warnings | new authors: 0 | banner: mapped"
	)
	for name, want := range map[string]string{
		"before": all, "saved": some, "undone": all, "lateAnswer": all,
		"switched": "project b | new authors: 7",
	} {
		if got[name] != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got[name], want)
		}
	}
}
