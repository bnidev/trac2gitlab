# migration-preflight

## 1. Purpose

Gate the migration before any target mutation. Read-only against Trac and
GitLab. Produces `reports/preflight.md` and a verdict.

Historical timestamps and authors are mandatory. If the current credentials
cannot preserve them, the migration must not start. There is no
`--force`/`--ignore-permissions` bypass.

## 2. Required state

- `projects/<name>/migration.yaml`
- `projects/<name>/.env` with `GITLAB_TOKEN`, `TRAC_USER`, `TRAC_PASSWORD`
- `projects/<name>/mappings/users.yaml` (proposed; unresolved entries allowed
  only if the user explicitly accepts footers)

## 3. Workflow

1. **Check files.** If `migration.yaml`, `.env`, or `users.yaml` is missing,
   stop and send the user back to `migration-init`.

2. **Run the engine check.**
   ```bash
   trac2gitlab preflight --project-dir projects/<name>
   ```
   It writes `reports/preflight.md` and exits non-zero on `BLOCKED` or
   `NOT READY`.

3. **Read the report.** Present the table. The verdict is one of:

   | Verdict | Meaning | Action |
   |---|---|---|
   | `READY` | all checks pass | proceed |
   | `READY WITH WARNINGS` | non-empty target, incomplete export, wiki pages included again since the last export (rerun `export`), Trac returned no tickets, milestones or wiki pages although `data/` has some (check the Trac user's permissions), unresolved users, mapped GitLab usernames that do not exist, plugin version, etc. | list every warning and get explicit acceptance |
   | `NOT READY` | Trac unreachable/methods missing, GitLab unreachable, identity file missing or unusable, target content (issue, milestone, or wiki page) would be overwritten, Trac wiki pages that would become the same GitLab page | stop; fix and rerun |
   | `BLOCKED` | current role cannot set historical timestamps | stop; no target writes |

4. **Permission gate.**
   - Required: GitLab project **Owner** or instance **Administrator**.
   - **Maintainer is insufficient** and must produce `BLOCKED`.
   - A live timestamp probe is deliberately not used: it would consume a
     sequential issue IID and break Trac-to-GitLab parity. Capability is
     inferred from role.
   - Historical authors additionally require shell/console access to the GitLab
     host for the one-time `trac2gitlab patch` step. Ask the user to confirm
     this access; the engine cannot check it.

5. **Identity gate.**
   ```bash
   trac2gitlab users validate --project-dir projects/<name> --check-gitlab
   ```
   - Unresolved users are allowed only if the user explicitly accepts the
     `Originally by ...` footer behavior.
   - A `GitLab users` warning names mapped usernames GitLab does not know. Ask
     the user for the correct username or to mark the entry unresolved; never
     pick a similar name yourself. If it says the lookup failed, the mapping is
     unverified, not wrong: fix the access and rerun.
   - A `Notification emails` warning means the import will email real people,
     because `import_options.assign_owners` is on and mapped ticket owners become
     assignees. Ask the user whether to turn off email notifications in the
     GitLab project first, or to turn the setting off; do not decide it yourself.
   - A `Git commits` warning names commits from `mappings/hg-changesets.json` that
     the GitLab project does not have. Ask the user to push the converted
     repository first, or to correct the mapping: links to them lead nowhere. If
     the issues are already imported, the user must first turn off "Auto-close
     referenced issues on default branch" in the GitLab project. Otherwise the
     push closes open issues that a commit message names.
   - Never invent a GitLab user.
   - Record the decision.

6. **Target gate.**
   - Confirm the target project is **fresh and empty** if exact
     `Trac #N → GitLab #N` parity matters.
   - If issues already exist, record the offset as a warning and get explicit
     confirmation before importing.
   - If preflight names issues, milestones, or wiki pages that would be
     overwritten, stop. The engine has no override. The user picks an empty
     project, or renames or removes that content in GitLab themselves. Never
     edit `data/trac-milestones.json` or `data/trac-wiki-pages.json` to get past
     this check.
   - If preflight names Trac wiki pages that would become the same GitLab page,
     stop and ask the user which way to go: they rename one in Trac
     and export again, or they choose one to leave out with
     `wiki_exclude`. Do not choose the page yourself; its content is not migrated.

7. **Report and hand off.** Summarise: verdict, role, warnings, unresolved users,
   target issue count, and next step (`trac-to-gitlab`). Do not mutate GitLab.

## 4. Outputs

- `reports/preflight.md`
- A short summary to the user

## 5. Safety

- Strictly read-only. No issues, notes, uploads, wiki pages, or repository
  writes.
- No test issue/probe that consumes an IID.
- No secrets in the report.
- Do not accept `--force` or ignore a `BLOCKED` verdict.

## 6. Failure / retry

- Trac/GitLab unreachable: report the error, let the user fix credentials/VPN,
  rerun preflight.
- Role insufficient: the user must obtain Owner or Administrator access, then
  rerun. Rerunning preflight alone does not grant access.
- Identity gaps: resolve in `users.yaml` and rerun `users validate`.
- Preflight is safe to rerun; it writes only the report.
