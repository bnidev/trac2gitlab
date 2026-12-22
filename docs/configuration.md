# Configuration

Configuration lives in `projects/<name>/migration.yaml`. Paths inside it are
resolved relative to the project directory.

## Environment variables

Secrets and connection details can come from `.env` in the project directory or
from the process environment. Existing environment variables win over `.env`.

| Variable | Purpose |
|---|---|
| `GITLAB_URL` / `GITLAB_HOST` | GitLab base URL; `https://` is added if missing |
| `GITLAB_TOKEN` | Personal access token with `api` scope |
| `GITLAB_PROJECT` | Project path, e.g. `group/project` |
| `GITLAB_PROJECT_ID` | Numeric project ID (alternative to path) |
| `TRAC_URL` | Trac base URL, e.g. `https://trac.example.com/my-project` |
| `TRAC_USER` | Trac XML-RPC username |
| `TRAC_PASSWORD` | Trac XML-RPC password |
| `TRAC_HTACCESS_USER` / `TRAC_HTACCESS_PASSWORD` | Optional htaccess gate in front of Trac; when set, this pair goes on the wire instead of `TRAC_USER`/`TRAC_PASSWORD` |
| `GITLAB_HTACCESS_USER` / `GITLAB_HTACCESS_PASSWORD` | Optional htaccess gate in front of GitLab; composes with token auth |

Name the GitLab project by path or by ID. If both are set, in `migration.yaml` or
through these variables, they have to be the same project. Otherwise preflight
fails, and so does every other command that needs the project.

Never put tokens or passwords in `migration.yaml`.

## `migration.yaml`

```yaml
trac:
  base_url: https://trac.example.com
  rpc_path: /xmlrpc

gitlab:
  base_url: https://gitlab.example.com
  api_path: /api/v4
  project: group/project

export_options:
  include_wiki: true
  include_attachments: true
  include_ticket_history: true
  include_closed_tickets: true
  include_ticket_fields: true
  include_users: true
  export_dir: data
  wiki_exclude: []          # page names or globs to skip, e.g. [TracGuide, "Trac*"]
  wiki_exclude_authors: []  # skip pages whose latest author matches, e.g. [trac]

import_options:
  import_issues: true
  import_milestones: true
  import_notes: true
  import_attachments: true
  import_wiki: true
  users_file: mappings/users.yaml
  create_users: false
  assign_owners: false

references:
  enabled: true
  tickets_file: mappings/trac-tickets.json
  changesets_file: mappings/hg-changesets.json
  wiki_file: mappings/wiki-pages.json

labels:
  enabled: true
  prefix: trac
  create_missing: true
  fields: [type, priority, resolution, component, version, severity, status]
```

## Sections

| Section | Meaning |
|---|---|
| `trac` | Trac base URL and XML-RPC path |
| `gitlab` | GitLab base URL/API path and project (path or ID) |
| `export_options` | What `trac2gitlab export` pulls from Trac |
| `import_options` | Which phases `trac2gitlab migrate` runs, and the identity mapping |
| `references` | Ticket/changeset/wiki reference maps |
| `labels` | Trac field-to-label mapping |

### Assigning ticket owners

By default the importer names the Trac owner at the end of the issue text
(`Originally owned by ...`) and assigns nobody. To make owners with a GitLab user
the assignees:

```yaml
import_options:
  assign_owners: true
```

GitLab then emails them about their issues. See
[Limitations](limitations.md#gitlab-api) for how to prevent that.

### Skipping wiki pages

Trac ships its own documentation as wiki pages (the TracGuide set), and an
untouched page stays authored by Trac's system account. To keep them out of the
migration, exclude them at export:

```yaml
export_options:
  wiki_exclude_authors: [trac]   # pages whose latest author is the system user
  wiki_exclude: ["Trac*"]        # names or globs (path.Match)
```

`wiki_exclude_authors` matches the author of the **latest** revision, so a
default-named page that a human later edited (e.g. `WikiStart`) is kept. Both
options default to empty, which migrates every page. Excluded pages are logged
and not exported; references to them stay unchanged. Files that an older export
wrote to `data/wiki` stay there, but the import skips them, also when they are an
older version by another author. If you include a page
again later, [run the export again](limitations.md#markup-conversion).

An invalid glob, such as `[abc` with no closing `]`, matches no page. The
web wizard refuses one when you add it and marks any it finds in
`migration.yaml`, so you can remove it.

## Identity mapping

`mappings/users.yaml` maps Trac/HG authors to GitLab usernames:

```yaml
users:
  john-doe:
    trac_username: jdoe
    trac_display_name: John Doe
    gitlab: jdoe
    confidence: manual
  jane-doe:
    trac_username: jane
    action: unresolved
    confidence: manual
```

Any of `trac_username`, `trac_display_name`, `trac_email`, or `hg_author` can
match an author string. `confidence` is free text: `manual` for an entry typed by
a person, `email` for one that `discover --match-gitlab` filled in from an exact
email match. Several entries may name the same GitLab user. Unresolved authors become an explicit footer and are
skipped by the author patch pass. Ticket owners are
named in the issue text, unless you [assign them](#assigning-ticket-owners).

Validate the mapping with:

```bash
trac2gitlab users validate --project-dir projects/my-project --check-gitlab
```

## Reference maps

- `mappings/trac-tickets.json`: `{"tickets": {"1": 3}}`
- `mappings/hg-changesets.json`: `{"changesets": {"<hg-node>": "<git-sha>"}}`
- `mappings/wiki-pages.json`: `{"pages": {"Trac Page": "gitlab-slug"}}` (optional)

Missing files are allowed. Every exported ticket keeps its number in GitLab, so
`trac-tickets.json` is only needed to point a ticket at another issue.

### Changeset mapping

`mappings/hg-changesets.json` names the Git commit of each Trac changeset:

```json
{
  "changesets": {
    "1f0c3a5b7d9e2f4a6b8c0d1e3f5a7b9c1d2e4f60": "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"
  }
}
```

The keys are the revisions as Trac knows them, the values are full Git hashes.
trac2gitlab does not convert repositories and does not care which tool made the
file. With it:

- Changeset references, such as `changeset:1f0c3a5b7d9e`, become links to the
  commit.
- The comments that Trac's commit updater added to tickets are imported, with a
  link to the commit. Without a Git commit in the mapping, such a comment is
  [left out](limitations.md#changeset-comments).

Without the file, changeset references stay as text. References in comments that
are already imported are not corrected when you add or change the file.

For example, [hg-fast-export](https://github.com/frej/fast-export) converts a
Mercurial repository and keeps the hashes in two files. This script builds the
mapping from them. Run it in the converted Git repository, again after each
incremental conversion:

```bash
awk '
  BEGIN           { printf "{\"changesets\": {" }
  NR == FNR       { git[substr($1, 2)] = $2; next }
  ($2 + 1) in git { printf "%s\n  \"%s\": \"%s\"", (n++ ? "," : ""), substr($1, 2), git[$2 + 1] }
  END             { print "\n}}" }
' .git/hg2git-marks .git/hg2git-mapping > hg-changesets.json
```

Then copy `hg-changesets.json` to `mappings/` in the project directory. The
export creates this folder. Before the first export, create it yourself. The
hashes are only right as long as nobody rewrites the converted commits.

## Labels

`type=defect` becomes `trac:type:defect`. Existing labels are not removed;
missing labels are added on rerun. Set `labels.enabled: false` to disable the
mapping.
