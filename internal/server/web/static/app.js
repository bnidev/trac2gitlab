// trac2gitlab wizard. Vanilla JS, no external dependencies.
"use strict";

// ---- Icons (Lucide, ISC licence) ----
const ICONS = {
  "arrow-right-left": '<path d="m16 3 4 4-4 4"/><path d="M20 7H4"/><path d="m8 21-4-4 4-4"/><path d="M4 17h16"/>',
  "arrow-right": '<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>',
  "arrow-left": '<path d="m12 19-7-7 7-7"/><path d="M19 12H5"/>',
  "check": '<path d="M20 6 9 17l-5-5"/>',
  "lock": '<rect width="18" height="11" x="3" y="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  "folder-git": '<path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z"/><circle cx="12" cy="13" r="2"/><path d="M14 13h3"/><path d="M7 13h3"/>',
  "chevrons-up-down": '<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>',
  "chevron-right": '<path d="m9 18 6-6-6-6"/>',
  "shield-check": '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/>',
  "shield-alert": '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="M12 8v4"/><path d="M12 16h.01"/>',
  "file-text": '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/>',
  "x": '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  "plus": '<path d="M5 12h14"/><path d="M12 5v14"/>',
  "database": '<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5V19A9 3 0 0 0 21 19V5"/><path d="M3 12A9 3 0 0 0 21 12"/>',
  "git-merge": '<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 21V9a9 9 0 0 0 9 9"/>',
  "save": '<path d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7"/><path d="M7 3v4a1 1 0 0 0 1 1h7"/>',
  "plug": '<path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>',
  "download": '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>',
  "info": '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  "search": '<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>',
  "user-check": '<path d="m16 11 2 2 4-4"/><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/>',
  "refresh": '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>',
  "play": '<polygon points="6 3 20 12 6 21 6 3"/>',
  "copy": '<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  "circle-check": '<circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/>',
  "circle-x": '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
  "triangle-alert": '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  "loader": '<path d="M21 12a9 9 0 1 1-6.22-8.56"/>',
};

function icon(name, size) {
  const cls = "icon" + (size ? " " + size : "") + (name === "loader" ? " spin" : "");
  return '<svg class="' + cls + '" viewBox="0 0 24 24" aria-hidden="true">' + (ICONS[name] || "") + "</svg>";
}

function hydrateIcons(root) {
  root.querySelectorAll("[data-icon]").forEach(el => {
    el.insertAdjacentHTML("afterbegin", icon(el.dataset.icon, el.dataset.size));
    el.removeAttribute("data-icon");
  });
}

const $ = id => document.getElementById(id);
const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
// A session is one stay in one project. Opening a project or going home starts
// a new one; answers to requests from an older session are dropped.
let session = 0;
let leave, left = new Promise(r => { leave = r; });
function newSession() {
  session++;
  leave();
  left = new Promise(r => { leave = r; });
}

// api sends a request for the open project: it adds ?project=. When the
// session ends before the answer is read, the promise never settles, so the
// caller writes nothing and shows no error. busy() frees its button then.
async function api(path, opts) {
  const mine = session;
  const stale = () => mine !== session;
  const url = path + (path.includes("?") ? "&" : "?") + "project=" + encodeURIComponent(app.project || "");
  let res, body;
  try {
    res = await fetch(url, opts);
    body = await res.blob();
  } catch (e) {
    if (stale()) return new Promise(() => {});
    throw e;
  }
  if (stale()) return new Promise(() => {});
  return new Response(body, {status: res.status, statusText: res.statusText, headers: res.headers});
}

// apiJSON reads a project resource.
async function apiJSON(path) {
  const res = await api(path);
  if (!res.ok) throw new Error(await errText(res));
  return res.json();
}

// getJSON reads a resource that belongs to no open project.
async function getJSON(url) {
  const res = await fetch(url);
  if (!res.ok) throw new Error(await errText(res));
  return res.json();
}

// errText reads an error response that may be JSON or plain text
// (http.Error writes plain text).
async function errText(res) {
  const raw = await res.text();
  try {
    const body = JSON.parse(raw);
    return body.error || body.message || raw;
  } catch {
    return raw.trim();
  }
}

// noResponse is true when fetch got no answer: Chrome, Firefox and Safari word it differently.
function noResponse(e) {
  return e instanceof TypeError && /^(Failed to fetch|NetworkError|Load failed)/.test(e.message);
}

function netMessage(e) {
  return noResponse(e) ? "No response. Is trac2gitlab serve still running?" : e.message;
}

// busy marks btn busy until fn settles, or until the session ends: an answer
// that api() drops never settles fn, and the button must not stay stuck.
async function busy(btn, label, fn) {
  const html = btn.innerHTML;
  btn.disabled = true;
  btn.setAttribute("aria-busy", "true");
  btn.innerHTML = icon("loader") + esc(label);
  try {
    return await Promise.race([fn(), left.then(() => undefined)]);
  } finally {
    btn.innerHTML = html;
    btn.disabled = false;
    btn.removeAttribute("aria-busy");
  }
}

// ---- Status vocabulary ----
function kindOf(verdict) {
  const v = (verdict || "").toUpperCase();
  if (/BLOCKED|NOT READY|FAIL/.test(v)) return "fail";
  if (/WARN/.test(v)) return "warn";
  if (/READY|PASS/.test(v)) return "ok";
  return "";
}

const KIND_ICON = {ok: "circle-check", warn: "triangle-alert", fail: "circle-x", run: "loader", "": "info"};

function pill(text, kind) {
  const ic = {ok: "check", warn: "triangle-alert", fail: "circle-x", run: "loader"}[kind];
  return '<span class="pill ' + (kind || "") + '">' + (ic ? icon(ic) : "") + esc(text) + "</span>";
}

// extraHTML is trusted markup appended under the detail (a progress bar).
function setBanner(el, kind, title, detail, extraHTML = "") {
  el.className = "banner " + (kind || "");
  el.innerHTML = icon(KIND_ICON[kind || ""], "lg") + "<div><strong>" + esc(title) + "</strong>" +
    (detail ? "<span>" + esc(detail) + "</span>" : "") + extraHTML + "</div>";
}

function setNote(el, kind, text) {
  el.hidden = false;
  el.className = "note " + (kind || "");
  el.innerHTML = icon(KIND_ICON[kind || ""]) + "<span>" + esc(text) + "</span>";
}

function setPill(el, text, kind) {
  el.outerHTML = pill(text, kind).replace("<span ", '<span id="' + el.id + '" ');
}

function titleCase(v) {
  const s = (v || "").toLowerCase();
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// ---- Steps ----
const STEPS = [
  {id: "connect", title: "Connect", risk: "Local config", next: "Export reads tickets, wiki, milestones and attachments from Trac into data/. Trac is never modified."},
  {id: "export", title: "Export", risk: "Reads Trac", next: "Discover authors from the export, then map them to GitLab users in mappings/users.yaml."},
  {id: "identities", title: "Identities", risk: "Local mapping", next: "Preflight runs read-only checks against Trac and GitLab. Nothing is written."},
  {id: "preflight", title: "Preflight", risk: "Read-only checks", next: "The dry-run plans every phase and shows counts. Nothing is written to GitLab."},
  {id: "dryrun", title: "Dry-run", risk: "No GitLab writes", next: "Execute writes to GitLab after you type the project path to confirm."},
  {id: "execute", title: "Execute", risk: "Writes to GitLab", writes: true, next: "Restore historical authors with the patch script, then validate source against target."},
  {id: "finish", title: "Patch & validate", risk: "Runs on GitLab host", next: "Review reports/validation.md and the remaining warnings. Trac can then be archived."},
];

const app = {
  project: null,
  step: "connect",
  projects: [],
  conn: {},
  preflight: null,
  users: null,
  status: null,
  validation: null,
  job: null,
  jobTrouble: null, // {title, text} while the running job's state cannot be read
  tested: {trac: null, gitlab: null},
  patchApply: false,
  patchHost: false,
  userFilter: "all",
  usersDraft: {},
  hasGitlabToken: false,
};

// c is app for the open project, or a per-project context built by projectOverview.
function stepState(c = app) {
  const pre = kindOf(c.preflight?.verdict);
  const phases = c.status?.Phases || {};
  const ran = Object.keys(phases).length > 0;
  const jobDone = kind => c.job && c.job.kind === kind && c.job.status === "completed";
  // The last real run: the top-level record, or LastExecute when a newer dry-run replaced it there.
  const real = c.status?.DryRun ? c.status.LastExecute : c.status;
  const realRan = Object.keys(real?.Phases || {}).length > 0;
  // It counts for the GitLab target it wrote to; done also needs the export it ran with.
  const onTarget = realRan && c.status.SameTarget !== false;
  const current = onTarget && c.status.SameExport !== false;
  const executed = current && real.Status === "completed";
  const p = c.projects.find(x => x.name === c.project) || {};
  // A validation counts, passed or failed, only for the target, export and execute it checked.
  // A pass also needs that execute to count and a complete export.
  const validated = !!p.hasValidation && !c.status?.ValidationOutdated;
  const validationFailed = validated && kindOf(p.validationVerdict) === "fail";
  return {
    // Connected means both services are known good: a Test button result, else preflight's checks.
    connect: !!(c.conn.tracBaseUrl && c.conn.gitlabUrl && c.conn.gitlabProject) &&
      (c.tested.trac ?? preflightService("trac", c.preflight)) === true &&
      (c.tested.gitlab ?? preflightService("gitlab", c.preflight)) === true,
    export: (!!p.hasExport && !p.exportProblem) || jobDone("export"),
    exportProblem: c.job?.kind === "export" && c.job.status !== "failed" ? "" : p.exportProblem || "",
    identities: !!c.users?.exists && !!c.users?.users?.length && c.users.users.every(u => u.resolved) && !c.users.newAuthors,
    preflight: pre === "ok" || pre === "warn",
    dryrun: (ran && c.status?.DryRun && c.status.Status === "completed") || jobDone("dry-run") || executed,
    execute: executed,
    // The last real run was for another target or an older export.
    executeOutdated: realRan && !current,
    // The last real run ended with errors, or was cut off.
    executeProblem: !onTarget || (c.job?.kind === "execute" && c.job.status !== "failed") ? "" :
      real.Status === "failed" ? "Finished with errors" : real.Status === "running" && c.job?.status !== "running" ? "Interrupted" : "",
    finish: validated && !validationFailed && !p.exportProblem && (!realRan || current),
    validationFailed,
    finishProblem: validationFailed && !(c.job?.kind === "validate" && c.job.status !== "failed") ? "Validation failed" : "",
    preflightOk: pre === "ok" || pre === "warn",
    preflightKind: c.preflight?.exists ? pre : "",
    unresolved: (c.users?.users || []).filter(u => !u.resolved).length,
    connFail: (c.tested.trac ?? preflightService("trac", c.preflight)) === false || (c.tested.gitlab ?? preflightService("gitlab", c.preflight)) === false,
  };
}

// How the stepper shows one step: done, fail, warn or plain, plus the risk line.
function stepVisual(st, s, c = app) {
  let state = st[s.id] ? "done" : "";
  let risk = s.risk;
  if (s.id === "preflight" && st.preflightKind === "fail") { state = "fail"; risk = "NOT READY"; }
  if (s.id === "preflight" && st.preflightKind === "warn") { state = "warn"; risk = "READY WITH WARNINGS"; }
  if (s.id === "export" && st.exportProblem) { state = "fail"; risk = "Incomplete"; }
  if (s.id === "execute" && st.executeProblem) { state = "fail"; risk = st.executeProblem; }
  if (s.id === "finish" && st.finishProblem) { state = "fail"; risk = st.finishProblem; }
  if (s.id === "connect" && !state) risk = c.conn.tracBaseUrl && c.conn.gitlabUrl && c.conn.gitlabProject ? "Not tested" : "Not configured";
  if (s.id === "connect" && st.connFail) { state = "fail"; risk = "Connection failing"; }
  if (s.id === "identities" && st.unresolved && c.users?.exists) { state = "warn"; risk = st.unresolved + " unresolved"; }
  if (s.id === "identities" && c.users?.newAuthors) { state = "warn"; risk = c.users.newAuthors + " new"; }
  return {state, risk};
}

// The step a project stopped at: the first one not done. Home and Open both use it.
// A warning the user moved past, by running a later step, does not hold it back,
// and an unfinished Execute never goes back to Dry-run.
function currentStep(c = app) {
  const st = stepState(c);
  const ran = Object.keys(c.status?.Phases || {}).length > 0 || ["dry-run", "execute"].includes(c.job?.kind);
  const accepted = {identities: (ran || c.preflight?.exists) && !c.users?.newAuthors, preflight: ran};
  const executing = !!st.executeProblem || (c.job?.kind === "execute" && c.job.status === "running");
  const i = STEPS.findIndex(s => {
    if (s.id === "dryrun" && executing) return false;
    const {state} = stepVisual(st, s, c);
    return state !== "done" && !(state === "warn" && accepted[s.id]);
  });
  const step = i < 0 ? STEPS.length - 1 : i;
  return {step, kind: i < 0 ? "ok" : stepVisual(st, STEPS[step], c).state};
}

function renderSteps() {
  const st = stepState();
  const nav = $("steps");
  nav.innerHTML = "";
  STEPS.forEach((s, i) => {
    const locked = (s.id === "execute" && !st.preflightOk) || (s.id === "finish" && !st.execute && !st.finish && !st.executeProblem);
    const {state, risk} = stepVisual(st, s);
    const isCur = s.id === app.step;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "step" + (s.writes ? " writes" : "") + (isCur ? " current" : "") + (state ? " " + state : "") + (locked && !state ? " locked" : "");
    if (isCur) b.setAttribute("aria-current", "step");
    const badge = state === "done" ? icon("check", "sm") : state === "fail" ? icon("circle-x", "sm") : state === "warn" ? icon("triangle-alert", "sm") : locked ? icon("lock", "sm") : String(i + 1);
    b.innerHTML = '<span class="badge">' + badge + '</span><span><span class="label">' + esc(s.title) +
      '</span><span class="risk">' + esc(risk) + "</span></span>";
    b.addEventListener("click", () => showStep(s.id));
    nav.appendChild(b);
  });
  applyPrimaries(st);
  renderValidationBanner(st);
  const cur = nav.querySelector(".current");
  if (cur && nav.scrollWidth > nav.clientWidth) cur.scrollIntoView({inline: "center", block: "nearest"});
}

// One primary action per screen: the run button leads until its step passes, then Continue leads.
function applyPrimaries(st) {
  const p = st || stepState();
  const passed = {export: p.export, identities: p.identities, preflight: p.preflightOk, dryrun: p.dryrun};
  const runs = {export: "runExport", identities: "validateUsers", preflight: "runPreflight", dryrun: "runDryRun"};
  for (const [pane, ok] of Object.entries(passed)) {
    $(runs[pane]).classList.toggle("primary", !ok);
    const cont = document.querySelector("#pane-" + pane + " .actions [data-goto]:last-child");
    if (cont) cont.classList.toggle("primary", !!ok);
  }
}

// Counts every step change, so select can tell the user picked one while it loaded.
let stepPicks = 0;

// setURL records a view in the address bar. "push" adds a history entry so
// Back returns to the previous view; "replace" rewrites the current entry for
// automatic routing (default step, redirects, Back/Forward itself).
// A push never stacks on the step-less "#/name" entry a project load leaves.
let lastURL = location.href;
function setURL(url, how) {
  const loading = /^#\/[^/]+\/?$/.test(location.hash);
  if (how === "push" && new URL(url, location.href).href !== location.href && !loading) history.pushState(null, "", url);
  else history.replaceState(null, "", url);
  lastURL = location.href;
}

function showStep(id, how = "push") {
  stepPicks++;
  app.step = id;
  for (const s of STEPS) $("pane-" + s.id).hidden = s.id !== id;
  $("sNext").textContent = STEPS.find(s => s.id === id).next;
  renderSteps();
  if (id === "execute") renderGate();
  setURL("#/" + encodeURIComponent(app.project) + "/" + id, how);
  window.scrollTo({top: 0});
}

// ---- Views ----
function showHome(how = "push") {
  newSession();
  app.project = null;
  $("viewHome").hidden = false;
  $("viewWizard").hidden = true;
  $("projectSelect").value = "";
  setURL(location.pathname + location.search, how);
  setChips();
  renderHome();
}

function showWizard() {
  $("viewHome").hidden = true;
  $("viewWizard").hidden = false;
}

// ---- Projects ----
async function loadProjects() {
  app.projects = (await getJSON("/api/projects")) || [];
  const sel = $("projectSelect");
  sel.innerHTML = '<option value="">All migrations</option>' +
    app.projects.map(p => '<option value="' + esc(p.name) + '">' + esc(p.name) + "</option>").join("");
  sel.value = app.project || "";
}

async function projectOverview(p) {
  const pq = "?project=" + encodeURIComponent(p.name);
  const [conn, preflight, job, users, runState] = await Promise.all([
    getJSON("/api/project/connection" + pq).catch(() => ({})),
    getJSON("/api/preflight" + pq).catch(() => ({})),
    getJSON("/api/job" + pq).catch(() => ({})),
    getJSON("/api/users" + pq).catch(() => ({})),
    getJSON("/api/status" + pq).catch(() => ({})),
  ]);
  const ctx = {project: p.name, projects: app.projects, conn, preflight, job, users, status: runState, tested: {trac: conn.tracOk ?? null, gitlab: conn.gitlabOk ?? null}};
  let {step, kind} = currentStep(ctx);
  let status = stepVisual(stepState(ctx), STEPS[0], ctx).risk;
  if (stepState(ctx).connect) status = "Connected";
  if (p.hasPreflight) { status = preflight.verdict || "Preflight run"; kind = kind || kindOf(preflight.verdict); }
  if (stepState(ctx).executeProblem) { status = "Execute: " + stepState(ctx).executeProblem.toLowerCase(); kind = "fail"; }
  const {finish, validationFailed} = stepState(ctx);
  if (finish || validationFailed) {
    kind = kindOf(p.validationVerdict);
    status = kind === "fail" ? "Validation failed" : kind === "warn" ? "Validated with warnings" : "Validated";
  }
  if (p.hasValidation && p.exportProblem && !validationFailed) { kind = "fail"; status = "Export incomplete"; }
  if (job && job.status === "running") { status = titleCase(job.kind) + " running"; kind = "run"; }
  else if (job && job.status === "failed") { status = titleCase(job.kind) + " failed"; kind = "fail"; }
  return {p, conn, step, status, kind, validated: finish};
}

async function renderHome() {
  const body = $("projectRows");
  if (!app.projects.length) {
    body.innerHTML = '<tr><td colspan="5" class="empty">No migrations yet. Press <b>New migration</b>, or run <code>trac2gitlab init --project-dir projects/&lt;name&gt;</code>.</td></tr>';
    $("homeStats").innerHTML = "";
    return;
  }
  const rows = await Promise.all(app.projects.map(projectOverview));
  const count = k => rows.filter(r => r.kind === k).length;
  $("homeStats").innerHTML = [[rows.length, rows.length === 1 ? "project" : "projects"], [count("warn") + count("fail"), "need attention"], [count("run"), "running"], [rows.filter(r => r.validated).length, "validated"]]
    .map(([n, l]) => "<div><b>" + n + "</b>" + l + "</div>").join("");
  body.innerHTML = rows.map(r => {
    const segs = STEPS.map((s, i) => '<i class="' + (i < r.step ? "done" : i === r.step ? (r.kind || "") : "") + '"></i>').join("");
    const target = r.conn.gitlabUrl ? r.conn.gitlabUrl.replace(/^https?:\/\//, "") + (r.conn.gitlabProject ? " · " + r.conn.gitlabProject : "") : "not set";
    return '<tr class="clickable ' + (r.kind === "warn" || r.kind === "fail" ? r.kind : "") + '" data-name="' + esc(r.p.name) + '">' +
      '<td><span class="proj-name">' + icon("folder-git") + esc(r.p.name) + "</span></td>" +
      '<td class="detail mono">' + esc(target) + "</td>" +
      '<td><div class="segments">' + segs + '</div><span class="muted small">' + (r.step + 1) + " of 7 · " + esc(STEPS[r.step].title) + "</span></td>" +
      "<td>" + pill(r.status, r.kind) + "</td>" +
      '<td class="act"><button class="btn link" type="button">Open' + icon("chevron-right") + "</button></td></tr>";
  }).join("");
  body.querySelectorAll("tr[data-name]").forEach(tr => tr.addEventListener("click", () => select(tr.dataset.name)));
}

async function createProject(ev) {
  ev.preventDefault();
  const input = $("newProject");
  const name = input.value.trim();
  if (!name) return;
  $("createError").hidden = true;
  try {
    const res = await fetch("/api/projects", {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({name})});
    if (!res.ok) throw new Error(await errText(res));
    input.value = "";
    $("createForm").hidden = true;
    await loadProjects();
    await select(name, "connect");
  } catch (e) {
    setNote($("createError"), "fail", "Could not create project: " + netMessage(e));
  }
}

// ---- Connection ----
function preflightService(k, preflight = app.preflight) {
  const checks = preflight?.checks || [];
  const mine = checks.filter(c => new RegExp(k === "trac" ? "trac" : "gitlab", "i").test(c.name));
  if (!mine.length) return null;
  return mine.every(c => c.state !== "fail");
}

// Form fields per service, mapped to the saved values from /api/project/connection.
const SERVICE_FIELDS = {
  trac: {fTracUrl: "tracBaseUrl", fTracRpc: "tracRpcPath", fTracUser: "tracUser", fTracHtUser: "tracGateUser"},
  gitlab: {fGitlabUrl: "gitlabUrl", fGitlabProj: "gitlabProject", fGitlabHtUser: "gitlabGateUser"},
};
// Secrets are write-only: anything typed is an unsaved change.
const SERVICE_SECRETS = {trac: ["fTracPass", "fTracHtPass"], gitlab: ["fGitlabToken", "fGitlabHtPass"]};

// htaccess fields only count while their box is ticked: unticking removes the login.
const GATE_BOX = {fTracHtUser: "tracHtaccess", fTracHtPass: "tracHtaccess", fGitlabHtUser: "gitlabHtaccess", fGitlabHtPass: "gitlabHtaccess"};
function fieldValue(id) {
  return GATE_BOX[id] && !$(GATE_BOX[id]).checked ? "" : $(id).value;
}

function isDirty(kind) {
  if (!app.project) return false;
  for (const [id, key] of Object.entries(SERVICE_FIELDS[kind])) {
    if (fieldValue(id).trim() !== (app.conn[key] || "")) return true;
  }
  return SERVICE_SECRETS[kind].some(id => fieldValue(id) !== "");
}

function anyDirty() { return isDirty("trac") || isDirty("gitlab") || wikiDirty() || usersDirty(); }

// Leaving the project drops typed values, passwords included, so ask first.
function confirmDiscard() {
  return !anyDirty() || confirm("Discard unsaved changes?");
}

function setChips() {
  for (const k of ["trac", "gitlab"]) {
    const t = app.tested[k] ?? preflightService(k);
    const el = $(k === "trac" ? "chipTrac" : "chipGitlab");
    const name = k === "trac" ? "Trac" : "GitLab";
    el.className = "chip" + (t === true ? " ok" : t === false ? " fail" : "");
    const src = app.tested[k] === null && t !== null ? " (preflight)" : "";
    el.textContent = name + (t === true ? " reachable" : t === false ? " failing" : " not tested") + src;
    el.hidden = !app.project;
    const p = $(k === "trac" ? "tracPill" : "gitlabPill");
    const dirty = isDirty(k);
    if (dirty) setPill(p, "Unsaved changes", "warn");
    else setPill(p, t === true ? "Connected" : t === false ? "Failing" : "Not tested", t === true ? "ok" : t === false ? "fail" : "");
    // Save & test leads while there is something to do; once connected with nothing
    // unsaved it stays available but steps back, so the screen's next action stands out.
    $(k === "trac" ? "saveTrac" : "saveGitlab").classList.toggle("primary", dirty || app.tested[k] !== true);
  }
  renderConnBanner();
  if (app.project) renderSteps();
}

function renderConnBanner() {
  const el = $("connVerdict");
  if (!el || !app.project) return;
  const t = app.tested.trac ?? preflightService("trac"), g = app.tested.gitlab ?? preflightService("gitlab");
  const configured = !!(app.conn.tracBaseUrl && app.conn.gitlabUrl && app.conn.gitlabProject);
  if (!configured) setBanner(el, "", "Connection incomplete", "Fill in the Trac URL, GitLab URL and GitLab project, then press Save & test on each.");
  else if (t === false || g === false) setBanner(el, "fail", (t === false && g === false ? "Trac and GitLab are" : t === false ? "Trac is" : "GitLab is") + " failing", "Check the URL and credentials below, then press Save & test again.");
  else if (t && g) setBanner(el, "ok", "Both connections work", "Continue to the export.");
  else if (t || g) setBanner(el, "", (t ? "GitLab" : "Trac") + " not tested yet", "Press Save & test on " + (t ? "GitLab" : "Trac") + " to confirm its settings.");
  else setBanner(el, "", "Not tested yet", "Press Save & test on Trac and GitLab to confirm the settings.");
}

const STORED = "Stored. Leave blank to keep.";

async function loadConnection() {
  const body = await apiJSON("/api/project/connection");
  app.conn = body;
  app.tested = {trac: body.tracOk ?? null, gitlab: body.gitlabOk ?? null};
  $("fTracUrl").value = body.tracBaseUrl || "";
  $("fTracRpc").value = body.tracRpcPath || "";
  $("fGitlabUrl").value = body.gitlabUrl || "";
  $("fGitlabProj").value = body.gitlabProject || "";
  $("fTracUser").value = body.tracUser || "";
  $("fTracHtUser").value = body.tracGateUser || "";
  $("fGitlabHtUser").value = body.gitlabGateUser || "";
  const tracGate = !!body.tracGateUser || body.hasTracGatePassword;
  const gitlabGate = !!body.gitlabGateUser || body.hasGitlabGatePassword;
  $("tracHtaccess").checked = tracGate;
  $("tracHtaccessFields").hidden = !tracGate;
  $("gitlabHtaccess").checked = gitlabGate;
  $("gitlabHtaccessFields").hidden = !gitlabGate;
  app.hasGitlabToken = !!body.hasGitlabToken;
  if (app.users) renderUsers();
  for (const [id, has] of [["fTracPass", body.hasTracPassword], ["fTracHtPass", body.hasTracGatePassword], ["fGitlabHtPass", body.hasGitlabGatePassword], ["fGitlabToken", body.hasGitlabToken]]) {
    $(id).value = "";
    $(id).placeholder = has ? STORED : "Only sent, never shown";
  }
  $("hTracPass").textContent = body.hasTracPassword ? "Stored in .env. Clear the username to remove it." : "Saved to .env";
  const src = (body.tracBaseUrl || "").replace(/^https?:\/\//, "");
  $("sSource").textContent = src || "not set";
  $("sSource").title = body.tracBaseUrl || "";
  const tgt = body.gitlabUrl ? body.gitlabUrl.replace(/^https?:\/\//, "") + (body.gitlabProject ? " · " + body.gitlabProject : "") : "not set";
  $("sTarget").textContent = tgt;
  $("sTarget").title = tgt;
  $("confirmWord").textContent = body.gitlabProject || "the project path";
  setChips();
}

async function testConnection(kind) {
  if (!app.project) return;
  const el = $(kind === "trac" ? "tracTest" : "gitlabTest");
  const btn = $(kind === "trac" ? "testTrac" : "testGitlab");
  await busy(btn, "Testing…", async () => {
    try {
      const res = await api("/api/test/" + kind, {
        method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(servicePayload(kind)),
      });
      if (!res.ok) throw new Error(await errText(res));
      const body = await res.json();
      if (body.unsaved) {
        // Only a test of the saved settings counts for the Connect step.
        setNote(el, body.ok ? "warn" : "fail", body.ok
          ? "Works with the values above: " + body.message + ". Press Save & test to keep them."
          : "With the values above: " + body.message);
      } else {
        app.tested[kind] = !!body.ok;
        setNote(el, body.ok ? "ok" : "fail", body.message);
      }
    } catch (e) {
      setNote(el, "fail", "Test failed: " + netMessage(e));
    }
  });
  setChips();
}

// The service's fields as typed. Save stores them; Test checks them without storing.
function servicePayload(kind) {
  const v = fieldValue;
  return kind === "trac" ? {
    tracBaseUrl: v("fTracUrl"), tracRpcPath: v("fTracRpc"), tracUser: v("fTracUser"),
    tracPassword: v("fTracPass"), tracGateUser: v("fTracHtUser"), tracGatePass: v("fTracHtPass"),
  } : {
    gitlabUrl: v("fGitlabUrl"), gitlabToken: v("fGitlabToken"), gitlabProject: v("fGitlabProj"),
    gitlabGateUser: v("fGitlabHtUser"), gitlabGatePass: v("fGitlabHtPass"),
  };
}

// Save & test: store the service's fields, then test exactly what was saved,
// so a passing result counts for the Connect step right away.
async function saveService(kind) {
  const el = $(kind === "trac" ? "tracTest" : "gitlabTest");
  if (!app.project) return;
  const payload = servicePayload(kind);
  const saved = await busy($(kind === "trac" ? "saveTrac" : "saveGitlab"), "Saving…", async () => {
    try {
      const res = await api("/api/project/connection", {
        method: "PUT", headers: {"Content-Type": "application/json"}, body: JSON.stringify(payload),
      });
      if (!res.ok) throw new Error(await errText(res));
      await loadConnection();
      await loadPreflight(); // it only counts for the settings it checked
      await pollJob(); // so does the last execute
      return true;
    } catch (e) {
      setNote(el, "fail", "Save failed: " + netMessage(e));
      return false;
    }
  });
  if (saved) await testConnection(kind);
  setChips();
}

// ---- Preflight ----
function renderPreflight() {
  const pre = app.preflight || {};
  const kind = kindOf(pre.verdict);
  $("sPreflight").innerHTML = pre.exists ? pill(pre.verdict || "UNKNOWN", kind) : '<span class="muted">Not run</span>';
  if (!pre.exists) {
    setBanner($("verdict"), "", "Not run yet", "Preflight gates every GitLab write. It needs mappings/users.yaml.");
  } else if (pre.verdict === "OUTDATED") {
    setBanner($("verdict"), "warn", "Preflight is out of date", "The connection settings changed since it ran, or it ran outside the wizard. Run it again to unlock Execute.");
  } else {
    const detail = {
      ok: "You can continue to the dry-run.",
      warn: "You can continue to the dry-run. Review the warnings first; they will not block execution.",
      fail: "Execute stays locked. Fix " + ((pre.checks || []).filter(c => c.state === "fail").map(c => c.name).join(", ") || "the failing checks") +
        " using the result in each row, then run preflight again.",
    }[kind] || "";
    setBanner($("verdict"), kind, pre.verdict || "UNKNOWN VERDICT", detail);
  }
  const checks = pre.checks || [];
  $("checks").innerHTML = checks.length ? checks.map(c => {
    const k = c.state === "pass" ? "ok" : c.state;
    return '<tr class="' + (k === "ok" ? "" : k) + '"><td><b style="font-weight:500">' + esc(c.name) + '</b></td><td class="detail">' + esc(c.detail) +
      "</td><td>" + pill(c.state === "pass" ? "Pass" : c.state === "warn" ? "Warning" : "Fail", k) + "</td></tr>";
  }).join("") : '<tr><td colspan="3" class="empty">' + (pre.exists ? "No structured checks cached. Run preflight to refresh them." : "No checks yet.") + "</td></tr>";
  $("report").textContent = pre.exists ? pre.raw : "No reports/preflight.md yet. Press Run preflight, or run: trac2gitlab preflight --project-dir projects/" + app.project;
}

async function loadPreflight() {
  app.preflight = await apiJSON("/api/preflight");
  renderPreflight();
  setChips();
}

async function runPreflight() {
  if (!app.project) return;
  await busy($("runPreflight"), "Running…", async () => {
    try {
      const res = await api("/api/preflight/run", {method: "POST"});
      if (!res.ok) throw new Error(await errText(res));
      await res.json();
      await loadPreflight();
      await refreshStatus(); // preflight may have found another project at the same path
      await loadProjects();
    } catch (e) {
      setBanner($("verdict"), "fail", "Preflight could not run", netMessage(e));
    }
    renderSteps();
  });
}

// ---- Identities ----
// Edits live in app.usersDraft (key -> typed text) until saved. Typing never
// re-renders the table: that would drop the caret.
const usersDirty = () => Object.keys(app.usersDraft).length > 0;
const cleanUser = v => String(v).trim().replace(/^@/, "");
const savedGitLab = key => { const u = app.users?.users?.find(x => x.key === key); return u && u.resolved ? u.gitlab : ""; };

function userStatus(u) {
  if (u.key in app.usersDraft) return pill("Unsaved", "warn");
  const c = u.check;
  // An email match is a proposal: keep saying so until someone edits it.
  const origin = u.resolved && u.confidence === "email" ? '<div class="muted">Matched by email</div>' : "";
  if (c) {
    return (c.status === "found" ? pill("Found · id " + c.id, "ok")
      : pill("Not found", "fail") + '<div class="muted">' + esc(c.error || "") + "</div>") + origin;
  }
  return (u.resolved ? pill("Filled in", "") : pill("Unresolved", "warn")) + origin;
}

function syncUsersDirty() {
  const dirty = usersDirty();
  $("saveUsers").disabled = !dirty;
  $("revertUsers").hidden = !dirty;
}

function renderUsers() {
  const body = app.users;
  const tbody = $("users");
  const users = body?.users || [];
  const unresolved = users.filter(u => !u.resolved);
  $("cAll").textContent = users.length;
  $("cUnres").textContent = unresolved.length;
  $("cMapped").textContent = users.length - unresolved.length;
  $("sUsers").textContent = body?.exists ? (users.length - unresolved.length) + " of " + users.length + " mapped" : "No mapping yet";
  syncUsersDirty();
  $("matchEmail").disabled = !app.hasGitlabToken; // matching needs a stored token
  if (!app.hasGitlabToken) $("matchEmail").checked = false;
  else if (!app.matchTouched) $("matchEmail").checked = true;
  $("matchEmailLabel").title = !app.hasGitlabToken ? "Save a GitLab token on the Connect step to match by email." : "Needs an administrator token: GitLab hides other users' emails from everyone else.";
  if (!body?.exists) {
    tbody.innerHTML = '<tr><td colspan="3" class="empty">No mappings/users.yaml yet. Run the export, then press <b>Discover authors</b>.</td></tr>';
    return;
  }
  const list = users.filter(u => app.userFilter === "all" || (app.userFilter === "mapped") === !!u.resolved);
  tbody.innerHTML = list.length ? list.map(u => {
    const val = u.key in app.usersDraft ? app.usersDraft[u.key] : (u.resolved ? u.gitlab : "");
    return '<tr data-row="' + esc(u.key) + '" class="' + (u.resolved ? "" : "warn") + '"><td class="detail mono">' + ((u.aliases || []).map(esc).join("<br>") || "—") +
      '</td><td><input class="input" data-user="' + esc(u.key) + '" value="' + esc(val) + '" autocomplete="off" spellcheck="false" aria-label="GitLab username for ' + esc((u.aliases || [u.key])[0]) + '"></td>' +
      '<td data-status>' + userStatus(u) + "</td></tr>";
  }).join("") : '<tr><td colspan="3" class="empty">Nothing in this filter.</td></tr>';
}

function setUserDraft(key, text) {
  if (cleanUser(text) === savedGitLab(key)) delete app.usersDraft[key];
  else app.usersDraft[key] = text;
  const u = app.users.users.find(x => x.key === key);
  const cell = document.querySelector('#users tr[data-row="' + CSS.escape(key) + '"] [data-status]');
  if (u && cell) cell.innerHTML = userStatus(u);
  syncUsersDirty();
}

// saveUsers writes the draft. It resolves true when there was nothing to save
// or the save worked, so callers can stop on false.
async function saveUsers() {
  if (!usersDirty()) return true;
  let saved = false;
  await busy($("saveUsers"), "Saving…", async () => {
    try {
      const res = await api("/api/users", {method: "PUT", body: JSON.stringify({users: app.usersDraft})});
      if (!res.ok) throw new Error(await errText(res));
      const n = Object.keys(app.usersDraft).length;
      app.usersDraft = {};
      await loadUsers();
      setNote($("usersResult"), "ok", "Saved " + n + (n === 1 ? " entry" : " entries") + " to mappings/users.yaml.");
      saved = true;
    } catch (e) {
      setNote($("usersResult"), "fail", "Could not save. " + netMessage(e));
    }
  });
  syncUsersDirty();
  return saved;
}

function renderUsersVerdict() {
  if (app.users.error) setBanner($("usersVerdict"), "fail", "mappings/users.yaml does not parse", app.users.error);
  else if (!app.users.exists) setBanner($("usersVerdict"), "", "No mapping yet", "Run the export, then Discover authors.");
  else {
    const un = app.users.users.filter(u => !u.resolved).length;
    const fresh = app.users.newAuthors;
    if (fresh) setBanner($("usersVerdict"), "warn", fresh + (fresh === 1 ? " new author" : " new authors") + " in the export", "Press Discover authors to add them. The entries you already have stay as they are.");
    else if (un) setBanner($("usersVerdict"), "warn", un + " of " + app.users.users.length + " authors unresolved", "Type their GitLab usernames in the table and press Validate, or leave a field empty to keep the “Originally by” footer.");
    else setBanner($("usersVerdict"), "ok", "All " + app.users.users.length + " authors mapped", "Press Validate to confirm they exist in GitLab.");
  }
}

// The banner may hold the result of Discover or Validate. With keepBanner it is
// only replaced when the number of new authors changed.
let usersSeq = 0;
async function loadUsers(keepBanner = false) {
  const seq = ++usersSeq;
  const users = await apiJSON("/api/users");
  if (seq !== usersSeq) return; // a newer request superseded this answer
  const same = (users.newAuthors || 0) === (app.users?.newAuthors || 0);
  app.users = users;
  if (!keepBanner || !same) renderUsersVerdict();
  // The table can reload while someone types in it, when an export ends. Their
  // text is in the draft; put the caret back too.
  const el = document.activeElement, key = el?.dataset?.user;
  const caret = key === undefined ? null : [el.selectionStart, el.selectionEnd];
  renderUsers();
  const input = caret && document.querySelector('#users [data-user="' + CSS.escape(key) + '"]');
  if (input) { input.focus({preventScroll: true}); input.setSelectionRange(...caret); }
}

async function runDiscover() {
  if (!app.project) return;
  await busy($("runDiscover"), "Discovering…", async () => {
    try {
      const match = $("matchEmail").checked && !$("matchEmail").disabled;
      const res = await api("/api/discover/run" + (match ? "?matchGitlab=true" : ""), {method: "POST"});
      if (!res.ok) throw new Error(await errText(res));
      const body = await res.json();
      const existed = !!app.users?.exists, n = (body.authors || []).length;
      await loadUsers();
      if (existed) {
        if (n) setBanner($("usersVerdict"), "warn", "Added " + n + (n === 1 ? " author" : " authors"),
          (match ? body.email_matched + " matched by email in GitLab, so check those. " : "") + "Type the missing GitLab usernames, then Validate.");
        else setBanner($("usersVerdict"), "ok", "No new authors", "Everyone in the export is already in the table.");
      } else setBanner($("usersVerdict"), "warn", "Wrote mappings/users.yaml",
        n + " authors from " + body.tickets + " tickets and " + body.wiki_pages + " wiki pages" +
        (body.wiki_excluded ? " (" + body.wiki_excluded + " excluded pages skipped)" : "") + ". " +
        (match ? body.email_matched + " of " + n + " matched by email in GitLab, so check those. " : "") + "Type the other GitLab usernames, then Validate.");
    } catch (e) {
      setBanner($("usersVerdict"), "fail", "Discover failed", netMessage(e));
    }
    renderSteps();
  });
}

async function validateUsers() {
  if (!app.project) return;
  if (!(await saveUsers())) return;
  $("usersResult").hidden = true;
  await busy($("validateUsers"), "Checking GitLab…", async () => {
    try {
      const res = await api("/api/users/validate", {method: "POST"});
      if (!res.ok) throw new Error(await errText(res));
      const body = await res.json();
      if (body.users) app.users = {...app.users, exists: true, users: body.users};
      renderUsers();
      const el = $("usersVerdict");
      const missing = body.missing || [];
      const unresolved = body.unresolved || [];
      const unverified = !body.gitlabChecked && body.gitlabNote;
      if (body.error) setBanner(el, "fail", "Validation failed", body.error);
      else if (missing.length) setBanner(el, "fail", missing.length + " of " + body.total + " usernames not found in GitLab",
        "Fix them in the table, or empty the field to keep the “Originally by …” footer.");
      else if (unresolved.length) setBanner(el, "warn", unresolved.length + " of " + body.total + " unresolved",
        "They get an “Originally by …” footer and are skipped by the patch." + (unverified ? " " + body.gitlabNote : ""));
      else if (body.ok && body.gitlabChecked) setBanner(el, "ok", "All " + body.total + " identities exist in GitLab", "Every filled-in username was looked up in the target GitLab.");
      else setBanner(el, "warn", unverified && !body.ok ? "Could not verify the usernames in GitLab" : "All " + body.total + " identities are filled in", body.gitlabNote || "");
    } catch (e) {
      setBanner($("usersVerdict"), "fail", "Validation failed", netMessage(e));
    }
    renderSteps();
  });
}

// ---- Jobs, state, plan ----
const PHASE_ORDER = ["milestones", "labels", "issues", "notes", "comments", "attachments", "wiki"];

function sortedPhases(phases) {
  return Object.keys(phases).sort((a, b) => {
    const ia = PHASE_ORDER.indexOf(a), ib = PHASE_ORDER.indexOf(b);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b);
  });
}

// The phase table of one run: title names the run, footer says where it came from.
function phaseTable(phases, title, footer) {
  return '<div class="table-title">' + esc(title) + '</div><table class="table"><thead><tr><th>Phase</th><th class="num">Total</th><th class="num">Done</th><th class="num">Skipped</th><th class="num">Failed</th><th class="w-status">Status</th></tr></thead><tbody>' +
    sortedPhases(phases).map(n => {
      const p = phases[n];
      const k = p.Failed > 0 || p.Status === "failed" ? "fail" : p.Status === "completed" ? "ok" : p.Status === "running" ? "run" : "";
      const n0 = v => '<td class="num' + (v ? "" : " dim") + '">' + (v || 0).toLocaleString() + "</td>";
      return '<tr class="' + (k === "fail" ? "fail" : "") + '"><td><b style="font-weight:500">' + esc(titleCase(n)) + "</b>" +
        (p.Errors && p.Errors.length ? '<div class="muted small">' + esc(p.Errors.slice(0, 2).join(" · ")) + (p.Errors.length > 2 ? " · +" + (p.Errors.length - 2) + " more" : "") + "</div>" : "") +
        (p.SkipReason ? '<div class="muted small">' + esc(p.SkipReason) + "</div>" : "") +
        "</td>" + n0(p.Total) + n0(p.Completed) + n0(p.Skipped) + n0(p.Failed) + "<td>" + pill(titleCase(p.Status || "pending"), k) + "</td></tr>";
    }).join("") + '</tbody></table><div class="muted small" style="padding:10px 20px;border-top:1px solid var(--line)">' + footer + "</div>";
}

// A dry-run or execute that is running now, or null.
function liveRun() {
  const j = app.job;
  return j && j.status === "running" && (j.kind === "dry-run" || j.kind === "execute") ? j : null;
}

// The running job's phases in the shape of state/migration.yaml phases.
function jobPhases(job) {
  const status = s => app.jobTrouble && s.status === "running" ? "unknown" : s.status;
  return Object.fromEntries(job.steps.map(s => [s.name, {Status: status(s), Total: s.total, Completed: s.done, Failed: s.failed, Skipped: s.skipped, SkipReason: s.skipReason}]));
}

// Names the target of a real run; runs from older versions did not record it.
function executeTitle(run) {
  return "Last execute: written to " + (run.Target ? run.Target.URL.replace(/^https?:\/\//, "") + " / " + run.Target.Path : "GitLab");
}

function renderPlan() {
  const phases = app.status?.Phases || {};
  const names = sortedPhases(phases);
  const mode = app.status?.DryRun ? "dry-run" : "execute";
  // While a run is going, the table shows that run only, never an earlier one's numbers.
  const live = liveRun();
  const html = live && app.jobTrouble ? (live.steps?.length ? phaseTable(jobPhases(live), titleCase(live.kind) + ": the last counts this page received", "These counts can be out of date.")
      : '<div class="empty">No counts received from this ' + esc(live.kind) + ".</div>")
    : live && !live.steps?.length ? '<div class="empty">' + esc(titleCase(live.kind)) + " running: checking the GitLab target. The phases appear here when they start.</div>"
    : live ? phaseTable(jobPhases(live), live.kind === "execute" ? "Execute running: written to GitLab so far" : "Dry-run running: the plan so far",
      "Live counts from the running job. state/migration.yaml is updated when each phase ends.")
    : names.length ? phaseTable(phases, mode === "dry-run" ? "Last dry-run: the plan, nothing written" : executeTitle(app.status), "From the last " + mode + " in state/migration.yaml")
    : '<div class="empty">No plan yet. <button class="btn link" type="button" data-goto-dry>Go to dry-run' + icon("arrow-right") + "</button></div>";
  // A newer dry-run sits on top of the last real run: show that run's result too.
  const last = app.status?.DryRun ? app.status.LastExecute : null;
  const lastEl = $("lastExecute");
  lastEl.hidden = !Object.keys(last?.Phases || {}).length || live?.kind === "execute";
  lastEl.innerHTML = lastEl.hidden ? "" : phaseTable(last.Phases, executeTitle(last), "From the last execute" + (last.FinishedAt ? ", finished " + esc(ago(last.FinishedAt)) : "") + " in state/migration.yaml");
  document.querySelectorAll("[data-plan]").forEach(el => { el.innerHTML = html; });
  document.querySelectorAll("[data-goto-dry]").forEach(b => b.addEventListener("click", () => showStep("dryrun")));
  $("sCounts").innerHTML = names.length ? names.map(n => '<div class="stat"><span>' + esc(titleCase(n)) + '</span><b>' + (phases[n].Total || 0).toLocaleString() + "</b></div>").join("")
    : app.exportSum?.exists ? [["Issues", app.exportSum.tickets], ["Attachments", app.exportSum.attachments], ["Wiki", app.exportSum.wikiPages]]
        .map(([l, v]) => '<div class="stat"><span>' + l + '</span><b>' + v.toLocaleString() + "</b></div>").join("") +
        '<span class="muted small">From the export. The dry-run plans the exact counts.</span>'
    : '<span class="muted">Counts appear after the export.</span>';
}

async function refreshStatus() {
  app.status = await apiJSON("/api/status");
  renderPlan();
}

let pollTimer = null;

function ago(t) {
  const m = Math.round((Date.now() - new Date(t)) / 60000);
  if (!isFinite(m)) return "";
  return m < 1 ? "just now" : m < 60 ? m + " min ago" : m < 1440 ? Math.round(m / 60) + " h ago" : new Date(t).toLocaleDateString();
}

// The step a job is on, else the last one it reached.
function jobStep(job) {
  const steps = job?.steps || [];
  return steps.find(s => s.status === "running") || [...steps].reverse().find(s => s.status !== "pending") || null;
}

// "Issues: 340 of 2,000 · phase 2 of 5" while a job runs, else "".
function progressText(job) {
  const s = job?.status === "running" ? jobStep(job) : null;
  if (!s) return "";
  const count = s.total ? s.done.toLocaleString() + " of " + s.total.toLocaleString() : s.status === "running" ? "counting…" : "done";
  return titleCase(s.name) + ": " + count + " · " + (job.kind === "export" ? "step " : "phase ") + (job.steps.indexOf(s) + 1) + " of " + job.steps.length;
}

// A thin bar for the current step's done/total, or "" when there is nothing to draw.
function progressBar(job) {
  const s = job?.status === "running" ? jobStep(job) : null;
  if (!s || !s.total) return "";
  const pct = Math.min(100, Math.round(s.done / s.total * 100));
  return '<div class="progress" role="progressbar" aria-valuemin="0" aria-valuemax="' + s.total + '" aria-valuenow="' + s.done + '"><i style="width:' + pct + '%"></i></div>';
}

function renderJob() {
  const job = app.job;
  const logs = document.querySelectorAll("[data-log]");
  if (!job || job.exists === false) {
    $("sJob").textContent = "None in this session";
    $("executeVerdict").hidden = true;
    logs.forEach(l => { l.textContent = "No job yet."; });
    return;
  }
  const trouble = job.status === "running" ? app.jobTrouble : null;
  const kind = trouble ? "warn" : job.status === "completed" ? "ok" : job.status === "failed" ? "fail" : "run";
  $("sJob").textContent = titleCase(job.kind) + " " + (trouble ? "state unknown" : job.status) + (job.startedAt ? " · " + ago(job.startedAt) : "");
  logs.forEach(l => { l.textContent = (job.log || []).join("\n") || "…"; l.scrollTop = l.scrollHeight; });
  const title = trouble ? trouble.title : titleCase(job.kind) + " " + job.status;
  const progress = progressText(job);
  const detail = trouble ? trouble.text : job.error || (job.status === "running" ? (progress ? progress + ". " : "Job " + job.id + " is running. ") + (job.waiting ? job.waiting + ". " : "") + "This page updates every 2 seconds." : "Job " + job.id);
  const bar = trouble ? "" : progressBar(job);
  if (job.kind === "export") {
    setBanner($("exportVerdict"), kind, title, detail, bar);
    if (job.status !== "running") $("executeVerdict").hidden = true; // it was for the old export
  }
  if (job.kind === "dry-run") setBanner($("jobStatus"), kind, title, detail, bar);
  if (job.kind === "validate") setNote($("valVerdict"), kind, title + ". " + detail);
  if (job.kind === "execute") {
    setNote($("executeVerdict"), kind, title + ". " + detail);
    if (trouble) $("executeVerdict").hidden = true; // the banner says it; do not announce it twice
    if (job.status === "running") setBanner($("executeBanner"), kind, title, detail, bar);
  }
  if (job.kind === "dry-run" || job.kind === "execute") renderPlan();
}

let countsSeq = 0;
async function loadExportCounts() {
  const el = $("exportCounts"), seq = ++countsSeq;
  try {
    const sum = await apiJSON("/api/export/summary");
    if (seq !== countsSeq) return; // a newer request superseded this answer
    app.exportSum = sum;
    renderPlan();
    renderConversion(sum.exists ? sum.conversion : null);
    renderChangesets(sum.exists ? sum.changesets : null);
    renderIncludedAgain(sum.exists ? sum.includedAgain : "");
    renderGone(sum.exists ? sum : null);
    if (!sum.exists) { el.hidden = true; return; }
    el.textContent = "Exported: " + sum.tickets + " tickets, " + sum.comments + " comments, " +
      sum.attachments + " attachments, " + sum.wikiPages + " wiki pages" +
      (sum.wikiExcluded ? " (" + sum.wikiExcluded + " more excluded)" : "") + ".";
    el.hidden = false;
  } catch {
    if (seq !== countsSeq) return;
    el.hidden = true; renderConversion(null); renderChangesets(null); renderIncludedAgain(""); renderGone(null);
  }
}

// renderGone says what data/ still has but Trac does not, and which kinds Trac
// returned none of.
function renderGone(sum) {
  const el = $("goneInfo"), texts = [sum?.goneDoubt, sum?.gone].filter(Boolean);
  if (texts.length) setNote(el, sum.goneDoubt ? "warn" : "", texts.join(". ") + ".");
  else el.hidden = true;
}

// renderIncludedAgain names wiki pages that need a new export: at the top of the
// step and next to the button that saves the exclusions.
function renderIncludedAgain(text) {
  for (const el of document.querySelectorAll("[data-included-again]")) {
    if (text) setNote(el, "warn", text + ".");
    else el.hidden = true;
  }
}

// renderChangesets shows how many comments of Trac's commit updater have a Git
// commit, what happens to the others, and where a missing mapping belongs.
function renderChangesets(c) {
  const el = $("changesetInfo"), total = c ? c.imported + c.leftOut : 0;
  el.hidden = !total;
  if (!total) return;
  const text = total + (total === 1 ? " changeset comment, " : " changeset comments, ") + c.imported + " with a Git commit in the mapping. " + (c.text ? c.text + ". " : "");
  el.innerHTML = icon("info") + "<span>" + esc(text) +
    (c.missingFile ? "To import them, save the mapping as <code>" + esc(c.missingFile) + "</code> in the project directory. " : "") +
    (c.missingDir ? "The folder <code>" + esc(c.missingDir) + "</code> does not exist yet, so create it first. " : "") +
    (c.leftOut ? '<a href="https://bnidev.github.io/trac2gitlab/configuration#changeset-mapping" target="_blank" rel="noopener">How to build the mapping</a>' : "") + "</span>";
}

// renderConversion shows the export's conversion warnings: the count, and the
// list by ticket and wiki page. null hides both (no export, or one made before
// the warnings were kept).
function renderConversion(conv) {
  const none = $("conversionNone"), box = $("conversionBox");
  none.hidden = !conv || conv.warnings > 0;
  none.textContent = conv ? conv.text + ": all Trac markup was converted." : "";
  box.hidden = !conv || conv.warnings === 0;
  $("conversionSummary").textContent = conv ? conv.text : "";
  $("conversionList").innerHTML = !conv ? "" : conv.groups.flatMap(g => g.items.map((it, i) =>
    "<tr><td>" + (i ? "" : esc(g.object)) + "</td><td>" + esc(it.where) +
    "</td><td>" + esc(it.message) + "</td></tr>")).join("");
}

// clearJobBanners removes what the page says about jobs.
function clearJobBanners() {
  setBanner($("exportVerdict"), "", "No export job in this session", "Run the export after the Trac connection tests green.");
  setBanner($("jobStatus"), "", "No dry-run job in this session", "Run it after preflight to see what Execute will create.");
  for (const id of ["executeVerdict", "valVerdict"]) $(id).hidden = true;
}

// renderStoredRuns shows how the last export and dry-run ended according to the
// project folder, for the kinds the current job does not cover.
function renderStoredRuns() {
  const {export: exported, exportProblem} = stepState();
  if (app.job?.kind !== "export") {
    if (exportProblem) setBanner($("exportVerdict"), "fail", "The last export is incomplete", "What is missing will not be migrated. Run the export again. " + exportProblem);
    else if (exported) setBanner($("exportVerdict"), "ok", "Exported to projects/" + app.project + "/data/",
      "Next, map the authors on the Identities step. Run the export again only to refresh the data.");
  }
  if (app.job?.kind !== "dry-run" && app.status?.DryRun && app.status.Status === "running") {
    setBanner($("jobStatus"), "warn", "The last dry-run was interrupted", "Its plan is incomplete. Run the dry-run again. Nothing was written to GitLab.");
  }
}

// reloadProject reads the project again after trac2gitlab restarted: it may use
// another projects folder now. Unsaved input stays.
async function reloadProject() {
  await loadProjects();
  if (!app.projects.some(p => p.name === app.project)) {
    throw new Error("trac2gitlab serve runs, but it has no project " + app.project + ". Was it started with another projects folder?");
  }
  if (isDirty("trac") || isDirty("gitlab")) app.conn = await apiJSON("/api/project/connection");
  else await loadConnection();
  await Promise.all([loadPreflight(), loadUsers(), loadValidation(), refreshWiki(), loadExportCounts()]);
  app.status = await apiJSON("/api/status");
}

async function pollJob() {
  const before = app.job;
  const job = await apiJSON("/api/job");
  // Jobs live in memory: when the running one is gone, trac2gitlab has restarted.
  const gone = before?.status === "running" && before.startedAt !== job.startedAt;
  if (gone) await reloadProject();
  if (app.job !== before) return false; // a newer job or answer came first
  app.job = job;
  app.jobTrouble = null;
  if (gone) {
    clearJobBanners();
    renderStoredRuns();
    if (before.kind === "validate") setNote($("valVerdict"), "warn", "This page received no result from the last validate run. Run validate again.");
    renderPlan();
    if (app.step === "execute") renderGate();
  }
  renderJob();
  if (!app.job || app.job.exists === false || app.job.status !== "running") {
    await refreshStatus();
    // The mapping, for the count of new authors. Unsaved edits stay.
    if (app.job?.kind === "export") {
      // Also after a failed export: it replaced most of data/.
      await loadUsers().catch(() => {});
      await refreshWiki().catch(() => {});
      await loadExportCounts();
    }
    renderSteps();
    if (app.step === "execute") renderGate();
    else updateExecuteButton();
    return true;
  }
  return false;
}

// One failed request can be a hiccup; this many in a row are not.
const POLL_FAILURES = 3;

// jobTroubleFor says why the running job's state cannot be read, and what to do.
function jobTroubleFor(e, kind) {
  const run = {execute: "import", validate: "validation"}[kind] || kind;
  const advice = kind === "execute"
    ? "The import may be half done. This page shows its real state when it can read it again. If it was interrupted, execute again to continue."
    : "The " + run + " may have stopped. This page shows its real state when it can read it again.";
  return noResponse(e)
    ? {title: "Cannot reach trac2gitlab", text: netMessage(e) + " If not, start it again. " + advice}
    : {title: "Cannot read the state of the " + run, text: (e.message || "The answer was an error without a message").replace(/([^.?!])$/, "$1.") + " " + advice};
}

function startPolling() {
  if (pollTimer) clearInterval(pollTimer);
  app.jobTrouble = null;
  let failures = 0;
  const mine = session;
  const timer = pollTimer = setInterval(async () => {
    if (mine !== session) return clearInterval(timer);
    try {
      const ended = await pollJob();
      failures = 0;
      if (ended) {
        clearInterval(timer);
        if (app.job?.kind === "validate") await loadValidation();
        await loadProjects();
        renderSteps();
      }
    } catch (e) {
      // Keep polling. Render only a new message, so it is announced once.
      if (mine !== session || timer !== pollTimer || ++failures < POLL_FAILURES || app.job?.status !== "running") return;
      const trouble = jobTroubleFor(e, app.job.kind);
      if (trouble.title + trouble.text === app.jobTrouble?.title + app.jobTrouble?.text) return;
      app.jobTrouble = trouble;
      renderJob();
      updateExecuteButton();
    }
  }, 2000);
}

async function startRun(path, btn, onError) {
  if (!app.project) return;
  await busy(btn, "Starting…", async () => {
    try {
      if (app.job?.status === "running") await pollJob(); // it may be gone since the last poll
      const res = await api(path, {method: "POST"});
      if (!res.ok) throw new Error(await errText(res));
      app.job = await res.json();
      renderJob();
      startPolling();
    } catch (e) {
      onError(netMessage(e));
    }
  });
}

// ---- Execute gate ----
function renderGate() {
  const st = stepState();
  const word = app.conn.gitlabProject || "";
  const target = (app.conn.gitlabUrl || "").replace(/^https?:\/\//, "");
  $("gateTitle").textContent = "Write to " + (target ? target + " / " : "") + (word || "GitLab");
  const total = Object.values(app.status?.Phases || {}).reduce((n, p) => n + (p.Total || 0), 0);
  const items = [
    [st.preflightOk, "Preflight: " + (app.preflight?.exists ? app.preflight.verdict : "not run")],
    [st.dryrun ? true : "warn", st.dryrun ? "Dry-run finished" + (total ? ": " + total.toLocaleString() + " objects planned" : "") : "No completed dry-run yet. Recommended before executing, not required."],
    [!!word, word ? "Target project is " + word : "No GitLab project set on the Connect step."],
  ];
  $("gateChecks").innerHTML = items.map(([ok, t]) => {
    const c = ok === "warn" ? "warn" : ok ? "ok" : "no";
    return '<li class="' + c + '">' + icon(c === "warn" ? "triangle-alert" : ok ? "circle-check" : "circle-x") + esc(t) + "</li>";
  }).join("");
  if (app.job?.kind === "execute" && app.job.status === "running") renderJob();
  else if (!st.preflightOk) setBanner($("executeBanner"), "fail", "Locked: preflight is " + (app.preflight?.exists ? app.preflight.verdict : "not run"), "Execute unlocks at READY or READY WITH WARNINGS.");
  else if (st.executeProblem) setBanner($("executeBanner"), "fail", st.executeProblem, st.executeProblem === "Interrupted" ? "Execute again to resume. Finished objects are not created twice." : "See the errors below. Fix the cause and execute again to retry what failed, or continue to Patch & validate.");
  else if (st.execute) setBanner($("executeBanner"), "ok", "Executed", "Continue to Patch & validate.");
  else setBanner($("executeBanner"), "warn", "Ready to execute", (!st.executeOutdated ? "" : app.status.SameTarget
    ? "The Trac export is newer than the last execute. " : "The last execute wrote to another GitLab project. ") + "Review the plan, then type the project path to confirm. This writes to GitLab.");
  updateExecuteButton();
}

function updateExecuteButton() {
  const st = stepState();
  const word = app.conn.gitlabProject || "";
  $("confirmExecute").disabled = !st.preflightOk;
  const typed = $("confirmExecute").value.trim();
  const running = app.job && app.job.status === "running";
  const can = st.preflightOk && word && typed === word && !running;
  $("runExecute").disabled = !can;
  $("execReason").textContent = running ? (app.jobTrouble ? "Waiting for trac2gitlab." : "A job is running.") : !st.preflightOk ? "" : !word ? "Set the GitLab project first." : typed !== word ? "Type " + word + " to unlock." : "";
}

async function runExecute() {
  const word = app.conn.gitlabProject || "";
  if (!app.project || !word || $("confirmExecute").value.trim() !== word) return;
  const btn = $("runExecute");
  btn.disabled = true;
  try {
    const res = await api("/api/migrate/execute", {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({confirm: true}),
    });
    if (!res.ok) throw new Error(await errText(res));
    app.job = await res.json();
    $("confirmExecute").value = "";
    renderJob();
    startPolling();
  } catch (e) {
    setNote($("executeVerdict"), "fail", "Execute refused: " + netMessage(e));
  } finally {
    updateExecuteButton();
  }
}

// ---- Patch + validate ----
function clearPatch() {
  $("patchShell").textContent = "Press “Generate script” to build the patch for this project.";
  window.patchShell = null;
  $("copyPatch").disabled = true;
  $("patchVerdict").hidden = true;
}

// The script shown always belongs to the mode shown, so a change removes it.
function setPatchMode(apply) {
  if (app.patchApply !== apply) clearPatch();
  app.patchApply = apply;
  $("modeDry").setAttribute("aria-pressed", String(!apply));
  $("modeApply").setAttribute("aria-pressed", String(apply));
  $("modeApply").disabled = !$("patchReviewed").checked;
}

// Docker runs the script through docker exec in the named container; a host
// install (Linux package) runs gitlab-rails directly, so it has no container.
// The script shown always belongs to the install shown, so a change removes it.
function setPatchInstall(host) {
  if (app.patchHost !== host) clearPatch();
  app.patchHost = host;
  $("installDocker").setAttribute("aria-pressed", String(!host));
  $("installHost").setAttribute("aria-pressed", String(host));
  $("patchContainerLabel").hidden = host;
  $("patchContainer").hidden = host;
}

async function loadPatch() {
  if (!app.project) return;
  const apply = app.patchApply, host = app.patchHost, project = app.project, container = $("patchContainer").value.trim() || "gitlab";
  const outdated = () => apply !== app.patchApply || host !== app.patchHost || project !== app.project || container !== ($("patchContainer").value.trim() || "gitlab");
  await busy($("loadPatch"), "Generating…", async () => {
    try {
      const res = await api("/api/patch?apply=" + (apply ? "true" : "false") + (host ? "&omnibus=true" : "") + "&container=" + encodeURIComponent(container));
      if (!res.ok) throw new Error(await errText(res));
      const body = await res.json();
      if (outdated()) return;
      const un = body.unresolved || [];
      if (!body.shell) {
        clearPatch();
        $("patchShell").textContent = "No script needed: there is no author to change.";
        setNote($("patchVerdict"), "warn", body.reason + (un.length ? " " + un.length + " unresolved: " + un.join(", ") + "." : "") + " You can go on to Validation.");
        return;
      }
      $("patchShell").textContent = body.shell;
      window.patchShell = body.shell;
      $("copyPatch").disabled = false;
      const mode = apply ? "Apply script (DRY_RUN=false): this changes authors when you run it." : "Dry-run script: run it, review the output, then switch to Apply.";
      setNote($("patchVerdict"), apply ? "fail" : un.length ? "warn" : "ok",
        body.rows + " rows. " + mode + (un.length ? " " + un.length + " unresolved skipped: " + un.join(", ") + "." : ""));
    } catch (e) {
      if (outdated()) return;
      $("patchShell").textContent = "No script generated. See the error below.";
      window.patchShell = null;
      $("copyPatch").disabled = true;
      setNote($("patchVerdict"), "fail", "Patch unavailable: " + netMessage(e));
    }
  });
}

async function loadValidation() {
  const val = app.validation = await apiJSON("/api/validation");
  $("validation").textContent = val.exists ? val.raw : "No reports/validation.md yet.";
  renderValidationBanner();
}

function renderValidationBanner(st = stepState()) {
  const val = app.validation;
  if (!val) return;
  if (val.exists && st.exportProblem) {
    setBanner($("valBanner"), "fail", "Not validated: the last export is incomplete",
      "What is missing was not compared. Run the export again, then Execute and validate. " + st.exportProblem);
    return;
  }
  if (val.exists && app.status?.ValidationOutdated) {
    if (app.job?.kind !== "validate") $("valVerdict").hidden = true;
    setBanner($("valBanner"), "warn", "Not validated: the report is out of date", app.status.ValidationOutdated + (st.execute ? " Validate again." : " Execute, then validate again."));
    return;
  }
  const k = val.exists ? kindOf(val.verdict) : "";
  setBanner($("valBanner"), k, val.exists ? "Validation: " + (val.verdict || "report ready") : "Validation not run",
    val.exists ? {ok: "Source and target match.", warn: "Target matches with warnings. Review them in reports/validation.md.", fail: "Source and target differ. See reports/validation.md."}[k] || "See reports/validation.md." : "Run the patch, then validate to compare the export with GitLab.");
}

// ---- Wiki exclusions ----
// The server owns the exclusion rule. The panel edits a draft, asks
// /api/wiki/preview what it would do, and saves only the two config keys.
const sameText = (a, b) => String(a).trim().toLowerCase() === String(b).trim().toLowerCase();
const listKey = l => JSON.stringify([...l].map(v => v.trim()).sort());

function wikiDirty() {
  const w = app.wiki;
  return !!w && (listKey(w.draft.exclude) !== listKey(w.saved.exclude) || listKey(w.draft.excludeAuthors) !== listKey(w.saved.excludeAuthors));
}

function resetWiki() {
  app.wiki = null;
  $("wikiPanel").hidden = true;
  $("wikiResult").hidden = true;
  $("wikiGlob").value = "";
  $("wikiGlob").setAttribute("aria-invalid", "false");
  $("wikiGlobError").hidden = true;
}

async function loadWiki() {
  const sum = await apiJSON("/api/wiki");
  const saved = {exclude: [...sum.exclude], excludeAuthors: [...sum.excludeAuthors]};
  app.wiki = {saved, draft: {exclude: [...saved.exclude], excludeAuthors: [...saved.excludeAuthors]}, summary: sum, seq: 0, globError: app.wiki?.globError || ""};
  renderWiki();
}

// After a new export the saved rules may now match different pages, so
// re-ask the server instead of trusting the old summary.
async function refreshWiki() {
  if (!app.project) return;
  if (!app.wiki || !wikiDirty()) return loadWiki();
  return previewWiki();
}

let wikiTimer = null;
function schedulePreview() {
  renderWiki();
  clearTimeout(wikiTimer);
  wikiTimer = setTimeout(previewWiki, 150);
}

async function previewWiki() {
  const w = app.wiki;
  if (!w) return;
  const seq = ++w.seq;
  try {
    const res = await api("/api/wiki/preview", {method: "POST", body: JSON.stringify(w.draft)});
    if (!res.ok) throw new Error(await errText(res));
    const sum = await res.json();
    if (app.wiki !== w || seq !== w.seq) return; // a newer edit superseded this answer
    w.summary = sum;
    $("wikiResult").hidden = true;
    renderWiki();
  } catch (e) {
    if (app.wiki === w) setNote($("wikiResult"), "fail", "Preview failed. " + netMessage(e));
  }
}

function renderWiki() {
  const w = app.wiki;
  const sum = w?.summary;
  $("wikiPanel").hidden = !sum?.exists;
  if (!sum?.exists) return;
  const dirty = wikiDirty();

  $("wikiLead").textContent = sum.total + " pages exported. " + sum.kept + " will migrate, " + sum.excluded + " are excluded.";
  const rules = w.draft.exclude.length + w.draft.excludeAuthors.length;
  setPill($("wikiPill"), dirty ? "Unsaved changes" : rules ? "Saved" : "Everything migrates", dirty ? "warn" : rules ? "ok" : "");
  $("saveWiki").disabled = !dirty;
  $("revertWiki").hidden = !dirty;

  // Authors the draft lists but the export no longer has still need a row,
  // or they could never be unticked.
  const rows = [...sum.authors];
  for (const a of w.draft.excludeAuthors) {
    if (!rows.some(r => sameText(r.author, a))) rows.push({author: a, pages: 0, excluded: true, suggested: false});
  }
  $("wikiAuthors").innerHTML = rows.map(r =>
    "<tr" + (r.excluded ? ' class="warn"' : "") + '><td><label class="switch"><input type="checkbox" data-author="' + esc(r.author) + '"' +
    (r.excluded ? " checked" : "") + ' aria-label="Exclude pages last edited by ' + esc(r.author) + '"></label></td>' +
    '<td class="mono">' + esc(r.author) + '</td><td class="num">' + r.pages + '</td><td class="detail">' +
    (r.suggested ? "Untouched since one install day, looks like Trac's built-in pages" : r.pages ? "" : "No pages in this export") + "</td></tr>").join("");

  const hint = sum.authors.find(a => a.suggested && !a.excluded);
  $("wikiSuggest").hidden = !hint;
  if (hint) {
    $("wikiSuggestText").textContent = hint.author + " last edited " + hint.pages + " pages, all unchanged since a single day. That usually means Trac's own documentation. Check the list, then exclude it.";
    $("wikiApplySuggest").dataset.author = hint.author;
  }

  // A pattern saved before it was checked matches nothing; mark it so it can be removed.
  const bad = (sum.invalidExclude || []).filter(b => w.draft.exclude.includes(b.pattern));
  if (!w.globError) {
    const msg = bad.map(b => b.error + ". It matches nothing; remove it.").join(" ");
    $("wikiGlobError").textContent = msg;
    $("wikiGlobError").hidden = !msg;
  }
  $("wikiGlobs").innerHTML = w.draft.exclude.map(g =>
    '<span class="chip-rule' + (bad.some(b => b.pattern === g) ? " fail" : "") + '">' + esc(g) + '<button type="button" data-glob="' + esc(g) + '" aria-label="Remove ' + esc(g) + '">' + icon("x") + "</button></span>").join("");

  $("wikiPagesSummary").textContent = "Pages: " + sum.kept + " kept, " + sum.excluded + " excluded";
  $("wikiPages").innerHTML = sum.pages.map(p =>
    "<tr" + (p.excluded ? ' class="warn"' : "") + '><td class="mono">' + esc(p.name) + '</td><td class="detail mono">' + esc(p.author) +
    '</td><td class="num">' + p.versions + "</td><td>" + (p.excluded ? pill("Excluded", "warn") + '<div class="muted">' + esc(p.reason) + "</div>" : pill("Kept", "ok")) + "</td></tr>").join("");
}

function setWikiAuthor(author, on) {
  const w = app.wiki;
  w.draft.excludeAuthors = w.draft.excludeAuthors.filter(a => !sameText(a, author));
  if (on) w.draft.excludeAuthors.push(author);
  schedulePreview();
}

// The server checks a pattern before it joins the list. A refused one stays
// in the field with the reason next to it, so it can be corrected.
async function addWikiGlob() {
  const w = app.wiki;
  const input = $("wikiGlob");
  const v = input.value.trim();
  if (!w || !v) return;
  if (!w.draft.exclude.includes(v)) {
    let check;
    try {
      const res = await fetch("/api/wiki/pattern", {method: "POST", body: JSON.stringify({pattern: v})});
      if (!res.ok) throw new Error(await errText(res));
      check = await res.json();
    } catch (e) {
      check = {ok: false, error: "Could not check the pattern. " + netMessage(e)};
    }
    if (app.wiki !== w || input.value.trim() !== v) return; // the user moved on
    if (!check.ok) return setWikiGlobError(check.error);
    w.draft.exclude.push(v);
  }
  input.value = "";
  setWikiGlobError("");
  schedulePreview();
}

function setWikiGlobError(msg) {
  if (app.wiki) app.wiki.globError = msg;
  $("wikiGlob").setAttribute("aria-invalid", msg ? "true" : "false");
  if (msg) {
    $("wikiGlobError").textContent = msg;
    $("wikiGlobError").hidden = false;
    $("wikiGlob").focus();
  } else {
    renderWiki();
  }
}

async function saveWiki() {
  const w = app.wiki;
  if (!w || !wikiDirty()) return;
  const saved = await busy($("saveWiki"), "Saving…", async () => {
    try {
      const res = await api("/api/wiki/exclusions", {method: "PUT", body: JSON.stringify(w.draft)});
      if (!res.ok) throw new Error(await errText(res));
      await loadWiki();
      setNote($("wikiResult"), "ok", "Saved to migration.yaml. Files already exported stay in data/wiki, but import and validate skip excluded pages.");
      return true;
    } catch (e) {
      setNote($("wikiResult"), "fail", "Could not save. " + netMessage(e));
    }
  });
  renderWiki();
  if (!saved) return;
  // The counts, the conversion warnings and the new authors leave out excluded pages.
  await Promise.all([loadExportCounts(), loadUsers(true).catch(() => {})]);
  renderSteps();
}

// ---- Select project ----
// how "push" adds a history entry for a project the user opened; routing that
// already follows the URL (load, Back/Forward) passes "replace".
async function select(name, step, how = "push") {
  newSession();
  const picks = stepPicks;
  app.project = name;
  setURL("#/" + encodeURIComponent(name) + (step ? "/" + step : ""), how);
  app.tested = {trac: null, gitlab: null};
  app.job = null;
  app.exportSum = null;
  app.validation = null;
  resetWiki();
  app.usersDraft = {};
  app.matchTouched = false;
  $("usersResult").hidden = true;
  if (pollTimer) clearInterval(pollTimer);
  showWizard();
  $("projectSelect").value = name;
  $("sProject").textContent = "projects/" + name;
  document.querySelectorAll(".pdir").forEach(el => { el.textContent = "projects/" + name + "/"; });
  for (const id of ["tracTest", "gitlabTest", "patchVerdict"]) $(id).hidden = true;
  clearJobBanners();
  clearPatch();
  $("patchReviewed").checked = false;
  setPatchMode(false);
  setChips();
  // Once another project opens, api() drops the answers these wait for, so
  // nothing below runs for a project that is no longer open.
  try {
    await Promise.all([loadConnection(), loadPreflight(), loadUsers(), refreshStatus(), loadValidation(), loadWiki(), loadExportCounts()]);
    if (!(await pollJob())) startPolling();
    renderStoredRuns();
  } catch (e) {
    setBanner($("verdict"), "fail", "Could not load project", netMessage(e));
  }
  // A step the user picked while the project loaded wins over the default.
  const picked = stepPicks !== picks && STEPS.some(s => s.id === app.step);
  showStep(picked ? app.step : step || STEPS[currentStep().step].id, "replace");
}

// ---- Wire up ----
document.addEventListener("DOMContentLoaded", async () => {
  hydrateIcons(document);
  $("homeLink").addEventListener("click", () => { if (confirmDiscard()) showHome(); });
  $("projectSelect").addEventListener("change", e => {
    if (!confirmDiscard()) { e.target.value = app.project || ""; return; }
    if (e.target.value) select(e.target.value); else showHome();
  });
  for (const kind of ["trac", "gitlab"]) {
    for (const id of [...Object.keys(SERVICE_FIELDS[kind]), ...SERVICE_SECRETS[kind]]) $(id).addEventListener("input", setChips);
  }
  window.addEventListener("beforeunload", e => { if (anyDirty()) e.preventDefault(); });
  $("showCreate").addEventListener("click", () => { $("createForm").hidden = false; $("newProject").focus(); });
  $("cancelCreate").addEventListener("click", () => { $("createForm").hidden = true; $("createError").hidden = true; });
  $("createForm").addEventListener("submit", createProject);
  $("saveTrac").addEventListener("click", () => saveService("trac"));
  $("saveGitlab").addEventListener("click", () => saveService("gitlab"));
  $("testTrac").addEventListener("click", () => testConnection("trac"));
  $("testGitlab").addEventListener("click", () => testConnection("gitlab"));
  for (const [box, fields] of [["tracHtaccess", "tracHtaccessFields"], ["gitlabHtaccess", "gitlabHtaccessFields"]]) {
    $(box).addEventListener("change", e => { $(fields).hidden = !e.target.checked; setChips(); });
  }
  document.querySelectorAll("[data-goto]").forEach(b => b.addEventListener("click", () => showStep(b.dataset.goto)));
  $("runPreflight").addEventListener("click", runPreflight);
  $("runDiscover").addEventListener("click", runDiscover);
  $("validateUsers").addEventListener("click", validateUsers);
  $("users").addEventListener("input", e => { if (e.target.dataset.user !== undefined) setUserDraft(e.target.dataset.user, e.target.value); });
  $("saveUsers").addEventListener("click", saveUsers);
  $("matchEmail").addEventListener("change", () => { app.matchTouched = true; });
  $("revertUsers").addEventListener("click", () => { app.usersDraft = {}; renderUsers(); });
  document.querySelectorAll("#userTabs .tab").forEach(t => t.addEventListener("click", () => {
    app.userFilter = t.dataset.filter;
    document.querySelectorAll("#userTabs .tab").forEach(x => x.setAttribute("aria-selected", String(x === t)));
    renderUsers();
  }));
  $("wikiAuthors").addEventListener("change", e => { if (e.target.dataset.author !== undefined) setWikiAuthor(e.target.dataset.author, e.target.checked); });
  $("wikiGlobs").addEventListener("click", e => {
    const b = e.target.closest("[data-glob]");
    if (!b) return;
    app.wiki.draft.exclude = app.wiki.draft.exclude.filter(g => g !== b.dataset.glob);
    schedulePreview();
  });
  $("wikiAddGlob").addEventListener("click", addWikiGlob);
  $("wikiGlob").addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); addWikiGlob(); } });
  $("wikiGlob").addEventListener("input", () => { if (app.wiki?.globError) setWikiGlobError(""); });
  $("wikiApplySuggest").addEventListener("click", e => setWikiAuthor(e.currentTarget.dataset.author, true));
  $("saveWiki").addEventListener("click", saveWiki);
  $("revertWiki").addEventListener("click", () => {
    app.wiki.draft = {exclude: [...app.wiki.saved.exclude], excludeAuthors: [...app.wiki.saved.excludeAuthors]};
    schedulePreview();
  });
  $("runExport").addEventListener("click", () => startRun("/api/export/run", $("runExport"),
    m => setBanner($("exportVerdict"), "fail", "Export failed to start", m)));
  $("runDryRun").addEventListener("click", () => startRun("/api/migrate/dry-run", $("runDryRun"),
    m => setBanner($("jobStatus"), "fail", "Dry-run failed to start", m)));
  $("runValidate").addEventListener("click", () => startRun("/api/validate/run", $("runValidate"),
    m => setNote($("valVerdict"), "fail", "Validate failed to start. " + m)));
  $("confirmExecute").addEventListener("input", updateExecuteButton);
  $("runExecute").addEventListener("click", runExecute);
  $("modeDry").addEventListener("click", () => setPatchMode(false));
  $("modeApply").addEventListener("click", () => setPatchMode(true));
  $("patchReviewed").addEventListener("change", e => { if (!e.target.checked) setPatchMode(false); else $("modeApply").disabled = false; });
  $("patchContainer").addEventListener("input", clearPatch);
  $("installDocker").addEventListener("click", () => setPatchInstall(false));
  $("installHost").addEventListener("click", () => setPatchInstall(true));
  $("loadPatch").addEventListener("click", loadPatch);
  $("copyPatch").addEventListener("click", async () => {
    if (!window.patchShell) return;
    try {
      await navigator.clipboard.writeText(window.patchShell);
      setNote($("patchVerdict"), "ok", "Script copied. Run it on the GitLab host.");
    } catch {
      setNote($("patchVerdict"), "warn", "Clipboard unavailable. Select the script text and copy it manually.");
    }
  });
  try {
    await loadProjects();
  } catch (e) {
    $("projectRows").innerHTML = '<tr><td colspan="5" class="empty">Could not load projects: ' + esc(netMessage(e)) + "</td></tr>";
  }
  // applyHash follows the address bar: on load, when the user edits the URL,
  // and on Back/Forward. setURL never fires these events, so lastURL only
  // differs here when the browser changed the URL.
  async function applyHash() {
    if (location.href === lastURL) return;
    const [, hashProject, hashStep] = decodeURIComponent(location.hash).match(/^#\/([^/]+)\/?([a-z]*)/) || [];
    const step = STEPS.some(s => s.id === hashStep) ? hashStep : undefined;
    const known = hashProject && app.projects.some(p => p.name === hashProject);
    // Leaving the project drops unsaved input: ask like the project menu, and
    // put the previous URL back without adding an entry if the user declines.
    if (app.project && (!known || hashProject !== app.project) && !confirmDiscard()) {
      history.replaceState(null, "", lastURL);
      return;
    }
    lastURL = location.href;
    if (known) {
      if (app.project !== hashProject) await select(hashProject, step, "replace");
      else if (step || app.step) showStep(step || app.step, "replace");
    } else {
      showHome("replace");
    }
  }
  lastURL = "";
  await applyHash();
  const follow = () => { applyHash().catch(() => {}); };
  window.addEventListener("popstate", follow);
  window.addEventListener("hashchange", follow);
});
