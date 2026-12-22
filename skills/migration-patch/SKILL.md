# migration-patch

## 1. Purpose

Restore historical issue and note authors on the GitLab host. GitLab's API
cannot set an author, so this is a one-time server-side step using
`gitlab-rails runner`.

## 2. Preconditions

- `trac2gitlab migrate --execute` has completed (or partially completed; rerun
  is idempotent).
- `data/trac-notes.json` and the exported tickets exist.
- `mappings/users.yaml` is approved.
- Preflight confirmed shell/console access to the GitLab host.
- The user has an admin/Owner token for the API and shell access for the runner.

## 3. Workflow

1. **Emit the dry run.**
   ```bash
   trac2gitlab patch --project-dir projects/<name>
   ```
   This prints one shell block. It passes its code on stdin to
   `gitlab-rails runner -` inside the GitLab container; no file is written. No
   changes are made because `DRY_RUN = true`. The block exits with the status of
   the runner.

2. **Hand the block to the user.** They run it on the GitLab host. If the
   container is not `gitlab`, use:
   ```bash
   trac2gitlab patch --project-dir projects/<name> --container <name>
   ```
   For an Omnibus host install, use `--omnibus` instead of `docker exec`.

3. **Review the dry run.** The output lists every `issue #N` / `note #N` that
   would change and any rows that are already correct or missing. If rows are
   skipped as unresolved, confirm that this matches the approved identity
   mapping.

4. **Apply.**
   ```bash
   trac2gitlab patch --project-dir projects/<name> --apply
   ```
   Give the user the new block to run on the host. The engine does not execute
   Rails itself.

   `patch` warns on stderr about unresolved authors and exits 0. Show the user
   that list; they accepted it at preflight. Treat a non-zero exit as a real
   failure and report it.

   If there is no author to change, stdout is empty, stderr gives the reason, and
   the exit status is 0. There is no block to run: tell the user the reason and go
   on to step 5. If the user expected authors, check `mappings/users.yaml`.

5. **Recheck.**
   ```bash
   trac2gitlab validate --project-dir projects/<name>
   ```
   Author warnings should clear. Remaining author warnings mean a mapping or
   patch failure; report them; do not silently accept them.

## 4. Outputs

- Updated `issues.author_id` / `notes.author_id` in GitLab
- A validation report showing author status

## 5. Safety

- Only `author_id` is changed. `closed_at` is set by the API during import.
- The script is idempotent: already-correct rows are skipped.
- Never run `gitlab-rails` automatically; the user runs the block on the host.
- Do not paste the block into a shared channel; it contains only IDs, but still
  treat it as operational output.
- Unresolved authors are skipped and keep their `Originally by ...` footer.
- Only issues and notes are reassigned. System notes (label changes,
  cross-reference "mentioned in …" notes, and the description update that
  appends the attachments section) keep the migration account, because they are
  actions the migration performed. See `docs/limitations.md`.

## 6. Failure / retry

- Container name wrong or `gitlab-rails` missing: fix `--container`/`--omnibus`
  and rerun. Nothing was changed.
- `look up GitLab user ...`: GitLab did not answer the lookup, so no script was
  printed. The mapping is unverified, not wrong. Fix the access and rerun.
- An author mapped only after the import: rerun `migrate --execute` first, which
  removes the footers of their issues and comments, then regenerate the patch.
- Partial apply: rerun the `--apply` block; already-correct rows are skipped.
- Author still wrong after apply: check `mappings/users.yaml`, rerun
  `users validate --check-gitlab`, then regenerate the patch.
- Wiki history/authors are not part of this step; wiki author/date lives in the
  page footer.
