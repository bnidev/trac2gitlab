# Getting started

This tutorial takes you from an empty project directory to a validated dry-run.

## Requirements

- A Trac instance with the XML-RPC plugin enabled. For Trac 1.4 and newer,
  install the plugin from [trac-hacks](https://trac-hacks.org/wiki/XmlRpcPlugin);
  the version on PyPI only works up to Trac 1.2.
- A GitLab project and a personal access token with `api` scope
- For historical authors: a GitLab admin or project Owner token, and shell
  access to the GitLab host for the final `patch` step

Use a **fresh, empty** GitLab project. GitLab issue IIDs are sequential and
never reused; pre-existing issues break 1:1 Trac-to-GitLab ID parity.

## Install

Download the archive for your Linux machine (`amd64` for Intel and AMD,
`arm64` for ARM) from the
[latest release](https://github.com/bnidev/trac2gitlab/releases/latest), check
it against `checksums.txt`, and unpack it:

```bash
sha256sum --check --ignore-missing checksums.txt
tar -xzf trac2gitlab_*_linux_amd64.tar.gz
./trac2gitlab version
```

To build from source instead, you need Go 1.24 or later:

```bash
git clone https://github.com/bnidev/trac2gitlab.git
cd trac2gitlab
go build -o trac2gitlab ./cmd/trac2gitlab
```

## Create a migration project

```bash
./trac2gitlab init --project-dir projects/my-project
```

This creates `projects/my-project/migration.yaml`. Edit it:

```yaml
trac:
  base_url: https://trac.example.com
  rpc_path: /xmlrpc

gitlab:
  base_url: https://gitlab.example.com
  api_path: /api/v4
  project: group/my-project
```

## Add credentials

Create `projects/my-project/.env`:

```text
GITLAB_TOKEN=...
TRAC_USER=...
TRAC_PASSWORD=...
```

`GITLAB_URL`/`GITLAB_HOST` and `GITLAB_PROJECT` may also be set in `.env` or
the environment. Existing environment variables win over `.env`. Secrets never
go into `migration.yaml`.

## Link the repository (optional)

If commits closed or named tickets, Trac's commit updater added a comment to the
ticket for each of them. These comments are only imported when trac2gitlab knows
the Git commit. Skip this step if you do not need them.

1. Convert the repository to Git with a tool of your choice.
2. Push it to the GitLab project with its commits unchanged. Rewriting them
   gives them other hashes. Push before you import the tickets: a later push can
   [close open issues](migration-flow.md#adding-the-changeset-mapping-later).
3. Save the list of old and new hashes as
   `projects/my-project/mappings/hg-changesets.json`. Create the `mappings`
   folder if it does not exist yet. See
   [Changeset mapping](configuration.md#changeset-mapping) for the format and an
   example.

You can also [add the mapping later](migration-flow.md#adding-the-changeset-mapping-later).

## Export from Trac

```bash
./trac2gitlab export --project-dir projects/my-project
```

This writes tickets, comments, wiki pages, and attachments under
`projects/my-project/data/`. Trac markup that could not be converted exactly is
listed in `data/conversion-warnings.json`; see
[Limitations](limitations.md#markup-conversion).

## Propose identities

```bash
./trac2gitlab discover --project-dir projects/my-project \
  --write-users mappings/users.yaml
```

Review the authors and map each to a GitLab username. Keep unknowns as
`action: unresolved`. With an administrator token, add `--match-gitlab` to fill
in authors whose email exactly matches a GitLab account; those entries carry
`confidence: email` so you can review them.

## Run the readiness check

```bash
./trac2gitlab preflight --project-dir projects/my-project
```

This is read-only. It writes `projects/my-project/reports/preflight.md` and
blocks on a role below Owner/Administrator, an unreachable source, or a missing
`mappings/users.yaml` (written by the previous two steps). It also warns about
every GitLab username in the mapping that does not exist, and about mapped Git
commits that are not in the project. To see each identity
resolved against GitLab:

```bash
./trac2gitlab users validate --project-dir projects/my-project --check-gitlab
```

## Review the import plan

```bash
./trac2gitlab migrate --project-dir projects/my-project
```

`migrate` defaults to `--dry-run`: it reads GitLab but writes nothing. Review
the log and `projects/my-project/state/migration.yaml`.

## Write to GitLab

Ticket owners are named in the issue text. To assign them instead, see
[Assigning ticket owners](configuration.md#assigning-ticket-owners).

```bash
./trac2gitlab migrate --project-dir projects/my-project --execute
```

## Restore historical authors

```bash
./trac2gitlab patch --project-dir projects/my-project
```

This prints a dry-run block. Paste it into the GitLab host shell (see
[Migration flow](migration-flow.md#author-patch)). After reviewing, emit the
applying block:

```bash
./trac2gitlab patch --project-dir projects/my-project --apply
```

## Validate

```bash
./trac2gitlab validate --project-dir projects/my-project
```

The report is written to `projects/my-project/reports/validation.md`. It also
lists the conversion warnings, the places in GitLab to check by hand. The
command exits non-zero on `FAIL`.

## Next

- [Configuration](configuration.md)
- [Limitations](limitations.md)
