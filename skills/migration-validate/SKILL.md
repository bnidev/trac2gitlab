# migration-validate

## 1. Purpose

Compare the Trac export with the GitLab target and produce the final verdict.
Read-only against both systems.

## 2. Preconditions

- `trac2gitlab migrate --execute` has completed.
- `trac2gitlab patch` has been applied if historical authors matter (otherwise
  author checks will warn).
- `data/` export and mapping files are present.

## 3. Workflow

1. **Run validation.**
   ```bash
   trac2gitlab validate --project-dir projects/<name>
   ```
   It writes `reports/validation.md` and exits non-zero on `FAIL`.

2. **Present the summary.**

   | Area | Expected | Found | Matched | Failed |
   |---|---|---|---|---|
   | Issues | | | | |
   | Notes | | | | |
   | Attachments | | | | |
   | Wiki | | | | |

   Notes and attachments are matched through `data/trac-notes.json` and
   `data/trac-attachments.json`; if those mapping files are missing the `Found`
   counts read 0. Expected wiki counts respect `export_options.wiki_exclude*`,
   and attachments of excluded pages are not counted at all.

   Then list errors and warnings.

3. **Interpret.**
   - **Errors** — missing issues/notes/attachments/wiki pages, or missing
     objects referenced by mappings. `FAIL`. A wiki page also counts as missing
     when the GitLab page with its name comes, or may come, from another Trac page.
     An exported comment without a recorded note is named too: rerun the import,
     which adds only the missing notes.
   - **Incomplete export** — `state/export.yaml` says the last export failed or
     was interrupted. Always `FAIL`, even when all counts match: what was never
     exported is not in the counts. The error names what failed.
   - **Wiki pages left out by the last export but no longer excluded** — a
     warning. GitLab has an old copy or none, and their conversion warnings are
     missing from the report. Rerun `export`, then `migrate` and `validate`.
   - **Gone from Trac** — tickets, milestones and wiki pages of an older export
     that the last one did not find. They are not imported or compared, and the
     verdict does not change. Tell the user. What an earlier import created from
     them stays in GitLab; only the user decides to delete it there.
   - **Other warnings** — timestamp drift, author not patched, owner not
     assigned, missing labels,
     unlinked attachments. Decide with the user whether each is acceptable.
   - **Conversion warnings** — Trac markup the export kept or changed, from
     `data/conversion-warnings.json`, and references the import kept as Trac text
     (worked out from `data/` and `mappings/`, not in that file), grouped by
     ticket and wiki page. Warnings of excluded wiki pages are left out here
     but stay in the file, so the file can list more. Listed warnings
     make the verdict `PASS WITH WARNINGS`. Each named place needs a manual look in
     GitLab; list them as remaining manual work. A warning that the file is
     missing means the export predates it: rerun the export.
   - `PASS` / `PASS WITH WARNINGS` / `FAIL` is the final status.

4. **Remediate and rerun.**
   - Incomplete export: rerun `export` until it succeeds, then `migrate` and
     `validate`.
   - Missing content: fix the cause and rerun `migrate` (idempotent).
   - `look up issue #N: ...`: GitLab did not answer the lookup, so the issue is
     unverified, not missing. Fix the cause, then rerun `validate`.
   - `look up GitLab user ...`: the same for a mapped user. Do not change the
     mapping because of it.
   - Author warnings: rerun `patch`, then `validate`.
   - Owner not assigned (only with `assign_owners: true`): the owner cannot read the GitLab project, or somebody changed
     the assignee. Give the owner access and rerun `migrate`, or accept it.
   - Owner neither assigned nor named in the text: rerun `migrate`.
   - Timestamp drift: compare the Trac value with the GitLab value; if it is a
     real limitation, document it; do not silently accept a migration-date
     fallback.

5. **Report.** Summarise:
   - verdict
   - counts per area
   - unresolved identities and any footer-only authors
   - warnings accepted by the user
   - remaining manual work (conversion warnings, attachments, wiki history, etc.)

## 4. Outputs

- `reports/validation.md`, which names the GitLab project it checked
- `state/validation.yaml`, the record of that project and the start time
- Final verdict and summary

## 5. Safety

- Strictly read-only. No target writes.
- Do not hide warnings; the user decides whether to accept them.
- Do not claim `PASS` when the report says `FAIL` or when the command exits
  non-zero.

## 6. Failure / retry

- Validation is safe to rerun after any fix.
- A result counts only for the GitLab project it checked. Validate again after
  a new target, export or `migrate --execute`.
- If the export is stale, rerun `trac2gitlab export` before validating.
- If the target was partially migrated, rerun `migrate` first; completed objects
  are skipped.
- Author warnings after `patch` usually mean an unresolved/incorrect mapping;
  fix `mappings/users.yaml` and regenerate the patch.
