# CLI reference

All commands accept the global flag:

```text
--project-dir string   migration project directory (default ".")
```

## `init`

```bash
trac2gitlab init --project-dir projects/my-project
```

Creates `migration.yaml` with defaults. Does not overwrite an existing config.

## `preflight`

```bash
trac2gitlab preflight --project-dir projects/my-project
```

Read-only readiness check. Writes `reports/preflight.md` with
`STATUS: READY | READY WITH WARNINGS | NOT READY | BLOCKED`.

Checks Trac XML-RPC, GitLab project/role, historical-timestamp capability,
target issue count, content in the target that would be overwritten (issues,
milestones, wiki pages), Trac wiki pages that would become the same GitLab page,
an incomplete export, wiki pages that the last export left out but that are no
longer excluded, an empty list from Trac although `data/` has content, unresolved identities, mapped GitLab usernames that do
not exist, and mapped Git commits that the imported text links to but the project
does not have. It looks up at most 500 commits and says so when there are more.
Preflight names every username GitLab does not know, as a warning; if the lookup
itself fails, it says so instead.

Exits non-zero on `BLOCKED` or `NOT READY`. Each error starts with the name of
the check it fails, and the wizard shows it in the row of that check. A missing
`mappings/users.yaml`, or one that cannot be used, fails the `Identities` check.

## `export`

```bash
trac2gitlab export --project-dir projects/my-project
```

Reads Trac over XML-RPC and writes tickets, comments, wiki pages, and
attachments under the configured export directory (default `data/`). Exits
non-zero and names what is missing when anything could not be exported; run it
again to complete the export.

It keeps the files of tickets, milestones and wiki pages that are gone from Trac, and
names them in the log. The other commands leave them out. See
[Content deleted or renamed in Trac](limitations.md#content-deleted-or-renamed-in-trac).

Trac markup that could not be converted exactly is listed in
`data/conversion-warnings.json` (an empty list when there is none). Each export
replaces the file. References that the import will keep as Trac text, such as an
image from another ticket, are logged and listed in the validation report.

## `discover`

```bash
trac2gitlab discover --project-dir projects/my-project
trac2gitlab discover --project-dir projects/my-project --write-users mappings/users.yaml
```

Summarises the export: ticket/comment/wiki/attachment counts and every author.
Wiki pages excluded by `wiki_exclude` or `wiki_exclude_authors` are skipped, so
their authors are not listed. `--write-users` writes a `users.yaml` skeleton with
all authors unresolved. If the file exists, it only adds the authors that are
missing, for example after a new export; existing entries stay as they are.

```bash
trac2gitlab discover --project-dir projects/my-project --match-gitlab \
  --write-users mappings/users.yaml
```

`--match-gitlab` is optional and needs `GITLAB_TOKEN` of an instance
administrator, because GitLab hides other users' email addresses from everyone
else. For each author whose Trac string contains an email, it looks for a GitLab
account with exactly that email. A hit is written as a filled-in entry with
`confidence: email`; every other author stays unresolved. If GitLab cannot be
reached or the token cannot see emails, the command fails and writes nothing.
Review the `confidence: email` entries before you migrate.

## `status`

```bash
trac2gitlab status --project-dir projects/my-project
trac2gitlab status --project-dir projects/my-project --json
```

Reads `state/migration.yaml` and prints the overall status, phase counters, first
error per phase, and a suggested next step. When the last run was a dry-run
after a real run, it also prints the last real run (`LastExecute` in `--json`).
For a real run it prints the GitLab project it wrote to (`Target` in `--json`).
`--json` is intended for agents/UI.
Does not require GitLab or Trac credentials.

## `migrate`

```bash
trac2gitlab migrate --project-dir projects/my-project            # dry-run
trac2gitlab migrate --project-dir projects/my-project --execute  # write
```

| Flag | Meaning |
|---|---|
| `--dry-run` | Read-only preview; default when neither flag is given |
| `--execute` | Write to GitLab |

Phases: milestones → issues → notes → attachments → wiki. Progress is written
to `state/migration.yaml`. `--dry-run` and `--execute` are mutually exclusive.

## `patch`

```bash
trac2gitlab patch --project-dir projects/my-project
trac2gitlab patch --project-dir projects/my-project --apply
```

Emits a copy-paste shell block that sets `issues.author_id` and
`notes.author_id` via `gitlab-rails runner`. Dry-run by default; `--apply`
emits the applying version.

Authors without a GitLab user are skipped. `patch` lists them as a warning on
stderr and still exits 0, because it only prints the script and you run it on
the GitLab host. Those items keep their "Originally by ..." footer. It exits
non-zero only on a real failure, such as an unreachable GitLab. If GitLab does
not answer the lookup of a mapped user, `patch` prints no script, because it
would lack that author.

If there is no author to change, `patch` prints no script. It gives the reason
on stderr, for example that no author is mapped to a GitLab user, and exits 0.
You can go on to `validate`.

The script leaves out issues and comments of tickets that are gone from Trac.

| Flag | Meaning |
|---|---|
| `--apply` | Set `DRY_RUN = false` in the emitted script |
| `--container` | GitLab container name (default `gitlab`) |
| `--omnibus` | Emit commands for a host install (no `docker exec`) |

## `validate`

```bash
trac2gitlab validate --project-dir projects/my-project
```

Compares the export with GitLab and writes `reports/validation.md`. Exits
non-zero on `FAIL`. The report also lists the conversion warnings and kept references,
grouped by ticket and wiki page, without those of excluded wiki pages; any of them
make the verdict `PASS WITH WARNINGS`. If the last export is incomplete, the verdict is `FAIL` and
the export error is named. It warns about wiki pages that the last export left out but
that are no longer excluded. It names what is gone from Trac and was therefore not
compared; that does not change the verdict. The report names the GitLab project it checked, and
`state/validation.yaml` records it.

## `users validate`

```bash
trac2gitlab users validate --project-dir projects/my-project
trac2gitlab users validate --project-dir projects/my-project --check-gitlab
```

Validates `mappings/users.yaml`. `--check-gitlab` resolves usernames to numeric
IDs. Exits non-zero if any user is unresolved.

| Flag | Meaning |
|---|---|
| `--users` | Path to `users.yaml`; defaults to `import_options.users_file` |
| `--check-gitlab` | Resolve GitLab usernames to IDs |

## `version`

```bash
trac2gitlab version
```

Prints the build version.
