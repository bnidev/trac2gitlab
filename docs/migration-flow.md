# Migration flow

```text
init → export → discover → preflight → users validate → migrate --dry-run → migrate --execute → patch → validate
```

## Project layout

```text
projects/<name>/
├── migration.yaml
├── .env                     # gitignored
├── mappings/
│   ├── users.yaml
│   ├── trac-tickets.json
│   ├── hg-changesets.json
│   └── wiki-pages.json
├── data/                    # export output
│   ├── tickets/
│   ├── wiki/
│   ├── conversion-warnings.json  # markup not converted exactly
│   ├── export-index.json    # what the last complete export found in Trac
│   ├── trac-milestones.json
│   ├── trac-notes.json
│   ├── trac-attachments.json
│   ├── trac-wiki-attachments.json
│   └── trac-wiki-pages.json
├── state/migration.yaml
├── state/export.yaml        # whether the last export was complete, excluded wiki pages
├── state/validation.yaml    # which GitLab project the last validation checked
├── reports/validation.md
└── work/
```

A new project only has `migration.yaml`. The other files and folders
appear when a step needs them. The export creates `mappings/`, so you can copy
the [changeset mapping](configuration.md#changeset-mapping) there.

## Phases

`migrate` runs these phases in order, skipping disabled ones:

1. milestones
2. issues (title, description, state, created/closed time, labels, milestone,
   owner in the text or as assignee)
3. notes (comments with original timestamps; uploads the attachments they refer to,
   so the links are there from the start)
4. attachments (upload the rest and link them from issue descriptions)
5. wiki (latest page version; attachments; footer with original author/date)

`migrate` defaults to `--dry-run`. Pass `--execute` to write.

## State and resume

`state/migration.yaml` records overall status and per-phase counters:

```yaml
status: failed
dry_run: false
started_at: 2026-11-09T13:00:00Z
phases:
  issues:
    status: completed
    total: 11
    completed: 11
    failed: 0
  notes:
    status: failed
    total: 20
    completed: 17
    failed: 3
    skipped: 16
    skip_reason: "16 changeset comments not imported: no Git commit in the mapping"
    errors:
      - "..."
```

A dry-run after a real run does not replace the real run's record: the file
then holds the dry-run at the top and the last real run under `last_execute`,
and the next `--execute` continues from `last_execute`.

A real run also records its GitLab project (`target`) and the export it imported
(`export_started_at`). The wizard shows Execute as done only while both match the
current target and export. After you change the GitLab project or export again,
the step is ready to execute again, and the old run's table names its target.
Only the last real run is kept. If you execute into project A, then B, and switch
back to A, Execute is no longer done for A. Running it again skips finished
objects. A state file from an older version has no target, so its run counts for
the current one until the next execute.

Per-object mappings (`data/trac-notes.json`, `data/trac-attachments.json`,
`data/trac-wiki-attachments.json`) let reruns skip completed objects. Rerun the
same command to retry failed work. `data/trac-milestones.json` records which
milestones the migration created, so a rerun can tell them from yours.
`data/trac-wiki-pages.json` records which Trac page each GitLab wiki page comes
from, so a rerun never replaces it with another one.

If `trac2gitlab serve` stops while a job runs, the job stops too. The open wizard
page says after about 6 seconds that it cannot reach trac2gitlab. Start
`trac2gitlab serve` again: the page then shows what was saved, without a reload.
After an interrupted Execute, execute again to continue.

`trac2gitlab status --project-dir projects/<name>` prints the current state;
add `--json` for agents/UI.

## Adding the changeset mapping later

[Changeset comments](limitations.md#changeset-comments) without a Git commit are
left out. To import them after a first Execute:

1. Turn off "Auto-close referenced issues on default branch" in the GitLab
   project, under Settings > Repository > Branch defaults. Otherwise the push
   closes open issues that an old commit message names, such as `fixes #14`.
2. Push the converted repository and save
   [`mappings/hg-changesets.json`](configuration.md#changeset-mapping).
3. Run `discover --write-users mappings/users.yaml` again. People who only wrote
   commits can be new authors.
4. Run `preflight`. It warns about mapped commits that the project does not have.
5. Run `migrate --execute` again. It adds only the missing comments.
6. Run `patch` again for their authors, then `validate`. You can turn
   the setting from step 1 on again.

## Author patch

GitLab's API cannot set an issue/note author. The importer creates them with the
admin/Owner token, then `patch` emits a script that sets `author_id` on the
GitLab host.

```bash
trac2gitlab patch --project-dir projects/my-project
```

Paste the output into the GitLab host shell. The block passes its code directly
to `gitlab-rails runner` inside the container. It leaves no file behind, and
blocks of several projects can run at the same time. If the runner fails, the
block ends with its exit status. Use `--container <name>` if the container is
not `gitlab`, or `--omnibus` on a host install (Linux package). In the web
wizard, the Patch & validate step offers the same choice, "Docker container"
(the default) or "Installed on the host", and generates the same script as the
CLI. When the dry-run looks right:

```bash
trac2gitlab patch --project-dir projects/my-project --apply
```

Unresolved authors are skipped and already have an explicit
`Originally by ...` footer. The script does not change assignees: `migrate` sets
those.

If no author of an issue or comment is mapped to an existing GitLab user, there
is nothing to change.
The CLI and the wizard then give the reason instead of a script. Go on to the
validation. To restore authors, map them in `mappings/users.yaml`, run
`migrate --execute` again to remove their footers, then run `patch` again.

## Validation

```bash
trac2gitlab validate --project-dir projects/my-project
```

The report covers issues, notes, attachments, wiki, labels, timestamps,
authors, and owners. Missing objects are errors, and so is a wiki page whose place
in GitLab is taken by another Trac page; author/timestamp drift and a
lost owner are warnings, and so is a mapped owner who is not the assignee when
`assign_owners` is on. It
also lists the conversion warnings and the references kept as Trac text, grouped
by ticket and wiki page.

The report names the GitLab project it checked, and `state/validation.yaml`
records it with the start time. In the wizard, a result counts, passed or
failed, only for that project. A newer export or execute makes it out of date,
and so does an execute that did not finish. Then the Patch & validate step says
why, and you validate again. A report from an older version has no record. It
counts for the project of the last execute, unless the file is older than that
execute or the last export. Without a recorded execute target it counts for any
project, so validate again if you changed the target.

If the last export is incomplete, the verdict is `FAIL` and the report names the
export error, because missing content cannot be compared. Rerun the export, then
migrate and validate again. Do the same when the report warns about wiki pages
that the last export left out but that are no longer excluded.

You can export again at any time, for example after a trial run. Tickets, milestones and
wiki pages that are gone from Trac by then are
[left out](limitations.md#content-deleted-or-renamed-in-trac), and the report names them.
