# Limitations

## GitLab API

- **Historical timestamps** require an admin or project Owner token.
  `created_at` and explicit `iid` are silently dropped for normal users.
- **Authors** cannot be set through the REST API. `trac2gitlab patch` sets
  `issues.author_id` / `notes.author_id` with `gitlab-rails runner` on the
  GitLab host.
- **`closed_at`** is the time of the last change to `closed` in the Trac
  ticket's history. A ticket without such a change, or an export made before
  status changes were exported, falls back to the ticket's last change; export
  again to get the real date. A rerun does not correct the close date of an
  issue that is already closed in GitLab, and `validate` then warns about
  `closed_at` drift.
- **Wiki history** is not preserved. Only the latest Trac page version is
  imported; the original author/date/version are recorded in a footer.
- **Attachment metadata** is not stored by GitLab. The importer writes the
  original uploader/date into the issue or wiki content.
- **System notes** (label changes, assignments, cross-reference “mentioned in …” notes, and
  the description update that appends the attachments section) are attributed
  to the **migration account**, and may carry the migration timestamp or a
  backdated one. They are actions the migration performed, not historical
  users, so they are deliberately left as the migration account rather than
  reassigned. Issue and note authors *are* restored by `trac2gitlab patch`.
- **Ticket owner**: the issue text names the owner (`Originally owned by ...`).
  With `import_options.assign_owners: true`, an owner mapped to a GitLab user
  becomes the assignee instead.
  GitLab only accepts a user who can read the project, and otherwise leaves the
  assignee out without an error. The importer then logs a warning and names the
  owner in the issue text, as it does for
  an owner without a GitLab user. An empty owner and Trac's placeholder
  `< default >` are not people and are left out. Earlier owners are not migrated.
- **Assignments notify people**: with `assign_owners: true`, GitLab sends the assignee an email about the
  new issue, its comments and its closing, and adds a to-do item, also for an
  issue that is closed. To prevent the emails, turn off "Enable email
  notifications" in the GitLab project settings (Settings > General >
  Visibility, project features, permissions) before the migration. The to-do
  items are still created.
- **Description history** from Trac is exported but not yet imported as notes.
- **Issue titles** are limited to 255 characters. A longer one is shortened, and
  the full title is put at the top of the description. Preflight names the
  tickets.
- **Keywords/custom fields** are not mapped to labels (standard fields are).

## Reference rewriting

- Code blocks, inline code and URLs are not rewritten.
- `comment:2:ticket:3` and `ticket:3#comment:2` link to the issue, not to the
  comment, because descriptions are imported before comments. In an issue title
  they stay as text.
- Other additions to a ticket number, such as `ticket:3#anchor` or
  `ticket:3?x=1`, also link to the issue. Without a label, the link text shows
  the addition: `#3#anchor`.
- References to several tickets, such as `ticket:1-3` or `ticket:1,2`, stay as
  text and are listed with the conversion warnings. `ticket:1, ticket:2`
  becomes two links.
- `#1-3` and `#1,3` stay as text too. They are only listed when
  the ticket mapping gives one of these tickets another issue number.
  Outside titles, a backslash (`\#1-3`) then keeps GitLab from linking `#1` to
  the wrong issue. It does not show. In a title, GitLab can still link it.
  Older versions changed the first number (`#9-3`). A rerun corrects that in
  issue titles, descriptions and wiki pages, but not in imported comments.
- References with a prefix, such as `trac:ticket:1` or `genshi:wiki:Page`, are
  links to another Trac (InterTrac). They stay as text and are listed with the
  conversion warnings. So is `see:ticket:1`, which Trac does not link either.
  Write a space after the colon to get a link.
- Issue titles cannot hold links. Only `ticket:3` becomes `#3` there; wiki and
  changeset references stay as text.
- A rerun also rewrites the ticket references of comments that an older version
  imported as text, unless the comment was edited in GitLab.
- Changeset references with quotes work too, with and without the repository
  name: `[changeset:"1f0c3a5b7d9e/repo" label]`.
- Changeset references shorter than a full hash resolve to the first matching
  prefix. Use full hashes in the mapping if collisions matter.
- Wiki links use the slug GitLab gives a page title. Use
  `mappings/wiki-pages.json` for overrides.
- A section in a wiki link (`[wiki:Page#section]`) is kept. The link opens
  the right page, but it only jumps to the section if GitLab's own heading
  anchor has the same name.
- Unknown ticket/changeset/wiki references are left unchanged. References such as
  `ticket:12`, `changeset:1a2b3c4d5e6f` and `wiki:Page` that stay as text are
  listed with the conversion warnings. So are links to a wiki page that is not
  imported: they stay in the form of the export, such as `[label](Page.md)`.
- Links in double brackets with a label, such as `[[ticket:12|label]]` and
  `[[changeset:1a2b3c4d5e6f|label]]`, work like the forms in single brackets.

## Changeset comments

Trac's commit updater adds a comment to each ticket that a commit message names:
`In [changeset:"1f0c3a5b7d9e/repo" ...]:` and the message. Such a comment is only
imported when the [changeset mapping](configuration.md#changeset-mapping) has a
Git commit for the changeset. It then keeps its date, author and message, and
links to the commit.

The others are left out, because they would name commits that do not exist in
GitLab. Their messages are still in the history of the repository. The
dry-run, Execute, the wizard and `reports/validation.md` say how many there are:
`16 changeset comments not imported: no Git commit in the mapping`.

- `validate` counts this as a warning, not as an error.
- A comment by a person that starts with `In [changeset:...]` is treated the
  same way. So is one that quotes a whole `#!CommitTicketReference` block, but
  only in an export made by an older version. A new export makes it a normal
  comment.
- With `references.enabled: false`, the mapping is not used, so all changeset
  comments are left out.
- Removing a commit from the mapping later does not delete its comment in GitLab.
- The mapping has no repository names. If several repositories share a revision
  number, use hashes.

## Content deleted or renamed in Trac

If you export more than once, tickets, milestones and wiki pages can disappear from
Trac in between. An export never deletes files, so theirs stay in `data/`. The import,
`validate` and all counts leave them out: they use what the last complete export found
in Trac. The export and `migrate` logs, the wizard's Export step and the validation
report name what is left out. The verdict does not change because of it.

- A renamed wiki page is imported under its new name only. If a page was deleted and
  created again, its old versions are not used.
- References to a ticket or page that is gone stay as text. A deleted ticket leaves a
  gap in the issue numbers.
- What an earlier import already created in GitLab stays there. `migrate` and `patch`
  do not change it, `validate` does not check it, and the mapping files keep its
  entries. Delete it in GitLab yourself if you do not want it.
- If only the upper and lower case of a page name changed after the page was imported,
  or a space became a dash, the new name needs the same GitLab page. `migrate` then
  stops and asks you to rename or delete that page in GitLab.
- Comments and attachments deleted from an existing ticket or page are not imported.
  If they were imported before, they stay in GitLab.

The list of what is in Trac is in `data/export-index.json`. All files in `data/` are
used, as if nothing were gone, in these cases:

- The last export failed or was interrupted. Run it again until it is complete.
- The last export was made by an older version, or the list cannot be read.
- Trac returned no tickets, no milestones or no wiki pages at all. Often the Trac user
  lacks a permission. This applies only to that kind, and the wizard, preflight and
  `validate` warn about it.

An export with `include_wiki: false` does not read the wiki. What the export before it
found still counts. Closed tickets count as existing with
`include_closed_tickets: false`.

If something is left out that is still in Trac, check that the Trac user can see it.

## Markup conversion

The export converts TracWiki markup to GitLab Markdown. What it cannot convert
exactly stays in the text and becomes a conversion warning. The export writes
them to `data/conversion-warnings.json`, replacing the list of the last
export, with the ticket or wiki page, the field (description, comment, or page)
and the message. Only imported text is listed: for a wiki page, its latest
version. The wizard's Export step shows them, and `validate` lists them
in `reports/validation.md`, grouped by ticket and wiki page. Check those places
in GitLab after the migration.

Both leave out warnings of wiki pages that `wiki_exclude` or
`wiki_exclude_authors` excludes, because these pages are not imported. The file
keeps them, so they come back when you no longer exclude the page.

An export does not read excluded wiki pages, and it leaves their files of an
older export in `data/wiki`. If you include such a page again, `data/` has an old
copy of it or none, and its conversion warnings are missing. The wizard's Export
step, preflight and `validate` then name the page and ask you to run the export
again. This is a warning and blocks nothing. It is gone after the next export.
The pages are recorded in `state/export.yaml`. An export made by an older version
has no such record, so nothing is reported until you run a new export.

The wizard and `validate` also list the references that the import cannot resolve and keeps as
Trac text. These depend on your mappings and configuration, so they are not in
the file. They are worked out from `data/` and `mappings/` each time, so they
show up before the import, and one that a new mapping resolves is gone.

::: v-pre

- Explicit heading anchors (`== Install == #setup`) are dropped. GitLab makes
  its own anchors from the heading text, so links to the old anchor break.
  Exports of older versions also dropped a ticket number at the end of a heading
  without closing equals signs (`== Fix #1`). Run the export again, then the
  import.
- As in Trac, a line that starts with spaces, one to six `=` and another space is
  a heading. So an indented line such as `  = 5` becomes one too. To keep
  such text, put it into a code block in Trac. Exports of older versions did not
  convert indented headings. Run the export again, then the import.
- `[[BR]]` in a heading becomes a space, as in Trac. Exports of older versions
  split the heading there. Run the export again, then the import.
- Lettered and roman lists (`a.`, `i.`) become numbered lists. Markdown has no
  other kind. Nesting is kept.
- `[[TOC]]` and `[[PageOutline]]` become GitLab's `[[_TOC_]]`, which takes no
  options: PageOutline options such as levels or a title, and TOC options such
  as `depth=2` or `heading=...`, are dropped. `[[TOC(PageA, PageB)]]`, a list
  of other pages, is kept as it is, also when it mixes pages and options. So is
  a TOC with `titleindex`, `sectionindex` or `from=`, which list other pages,
  or `nofloat`, which makes Trac show nothing.
- `{{{#!div ...}}}` and `{{{#!span ...}}}` wrappers are removed and their text
  is kept. Their `style` and `class` attributes are dropped. A
  `{{{#!CommitTicketReference ...}}}` block becomes its commit message. Other blocks with
  attributes, such as `{{{#!td style="..."}}}`, are kept as they are.
- `[[Image(file)]]` and `attachment:file` point at the uploaded attachment, in
  descriptions, comments and wiki pages. The forms with quotes
  (`attachment:"file"`) and with a label (`[attachment:file label]`) work too.
  Without quotes, the name ends at a space and does not include punctuation
  after it, as in Trac. References in code stay as they are.
- Only the attachments of the same ticket or wiki page are linked. A reference to
  another one's attachment (`attachment:file:ticket:3`), or to a file that is not
  there, is kept with a warning.
- An attachment that the description or page does not link is listed in its
  attachments section, also when only a comment or code names it.
- A rerun adds missing attachment links to comments that an older version
  imported. GitLab then marks these comments as edited. A comment that somebody
  changed in GitLab stays as it is.
- A link or macro that is escaped with `!` in Trac, such as `![[Page]]` or
  `![wiki:Page label]`, stays text. The `!` stays too. Where GitLab would make a
  link on its own, the text gets a backslash that GitLab does not show, for
  example `!\#1`. An export made by an older version holds broken images
  instead: run the export again, then the import.
- `[[http://example.org|label]]` and `[[mailto:a@b.c|label]]` keep their target.
  Links to other Trac objects, such as `[[source:trunk/x|label]]`,
  `[[milestone:1.0]]`, `[[report:1]]` or `[[query:status=new]]`, become text with
  a warning: `[source:trunk/x label]`. So do links with an unknown prefix, unless
  a wiki page has that name.
- Exports of older versions added `.md` to these links. The import repairs links
  to Trac objects. It cannot repair every URL: `http://example.org.md` could be
  right. Run the export again to fix those.
- URLs, email addresses and the targets of other links, such as
  `source:trunk/__init__.py`, are not formatted, even if they contain Trac
  markup such as `__` or `''`. As in Trac, a URL without brackets ends before
  punctuation or markup that follows it. Exports of older versions changed such
  URLs and addresses, for example to `http://example.org/x<u>y</u>z` or
  `a<u>b</u>c@example.org`. Run the export again, then the import.
- A definition list (` term:: text`) becomes a GitLab description list, which
  needs GitLab 17.7 or newer. As in Trac, the line must start with a space, and
  `::` must be followed by a space or the end of the line. Other text with `::`,
  such as `std::vector`, stays as it is. Unlike in Trac, a term can contain `::`
  itself: ` Foo::bar:: text`. Exports of older versions split every line with
  `::`. Run the export again, then the import.
- A table that is indented in Trac becomes a normal table. Trac shows it inside a
  quote. Exports of older versions turned a table indented by two or more spaces
  into a quote with the Trac markup in it. Run the export again, then the import.
- As in Trac, a line that starts with `||` is a table row, also without closing
  bars. This includes text such as `|| b && c` outside a code block. A backslash
  after the last bars continues the row on the next line, and `[[BR]]` in a cell
  becomes `<br>`. Exports of older versions left such rows as Trac markup, and
  split code with `||` in a cell into two cells. Run the export again, then the
  import.
- As in Trac, `!||` in a table row is text and does not end the cell. The same is
  true for `||` in a link such as `[wiki:Start a||b]`. Code with `\|` in a cell
  becomes a `<code>` element, because GitLab's Markdown cannot show it in a table
  otherwise. Exports of older versions split such cells, or lost a part of the
  table. Run the export again, then the import.
- Other macros with arguments, such as `[[TitleIndex(Parent/)]]`, are kept as
  they are. A macro without them, such as `[[TitleIndex]]`, becomes a page link.
  Trac's built-in macros of that kind get a warning; one from a plugin cannot be
  told from a page name.

:::

## Target project

- GitLab issue IIDs are sequential and never reused. Exact
  `Trac #N → GitLab #N` parity requires a **fresh empty project**.
- Pre-existing issues, including test/probe issues, shift all later IIDs.
- `migrate` refuses to run, dry-run included, when an issue number or wiki page
  it needs already holds content it did not create. Existing issues outside the
  exported ticket numbers only cause a preflight warning.
- The same applies to a milestone that has the title of a Trac milestone and that
  the run would change. One that already matches Trac is used as it is. The
  milestones a migration created are recorded in `data/trac-milestones.json`;
  without that file, a rerun treats them as existing content.
- GitLab turns spaces in a wiki page name into dashes and ignores upper and lower
  case. So Trac pages such as `My Page` and `My-Page`, or `Start` and `start`,
  cannot both exist there. Preflight, and `migrate` with or without `--execute`,
  name these pages and stop before anything is written. Either rename one of them
  in Trac and export again, or leave one out with
  [`wiki_exclude`](configuration.md#skipping-wiki-pages). If the names differ only
  in case, links to the page you leave out open the other one.
- `migrate` does not overwrite a wiki page that it imported from another Trac page,
  for example after you change `wiki_exclude`. Rename or delete that page in
  GitLab, then run again. `data/trac-wiki-pages.json` records which Trac page each
  GitLab page comes from. Versions that did not write this file could replace one
  of two such pages with the other. For their pages, the upper and lower case of
  the GitLab page name and the footer with the author, date and version decide. If
  these fit no page or more than one, `migrate` stops and names the page. If you
  deleted the other page's export, and both pages have the same author, date and
  version, this cannot be detected.
- The wizard refuses Execute while another of its projects is executing into the
  same GitLab project. GitLab is asked which project it is, so another spelling
  of the URL, or the ID instead of the path, makes no difference. Afterwards the
  other project needs a new preflight, because the target has changed. The
  wizard only knows about its own runs: it does not see `migrate --execute` on
  the command line or a second `trac2gitlab serve`, so never run those against
  the same GitLab project at the same time. After a restart it no longer asks
  for the new preflight; run it yourself.

## Source and transport

- Trac must expose XML-RPC at `<trac-url>/xmlrpc`.
- The engine does not scrape HTML and does not use a Trac MCP server. A local
  MCP server may still be useful for ad-hoc agent inspection.
- Trac author strings may be usernames, display names, or emails. Add the right
  aliases to `mappings/users.yaml`; unresolved authors get a footer.

## Failure behavior

- Per-object failures are recorded and skipped; the phase is marked failed and
  the command exits non-zero.
- An issue counts as missing only when GitLab answers 404. When the lookup fails
  in another way, for example with 403 or 500, that issue is recorded as a
  failure with the cause, in a dry-run too. The issues phase then neither creates
  nor changes it, and the next run tries again.
- The same applies when the lookup of a mapped user fails. Every issue and
  comment that needs this user is recorded as a failure and is not written, so
  it does not get a wrong `Originally by ...` footer. GitLab is asked once per
  phase, and the next run tries again.
- If the author of an imported comment is mapped later, a rerun removes the
  `Originally by ...` footer from the comment, as it does in issue descriptions.
  It also removes footers that an older version added after a failed lookup.
  GitLab then marks these comments as edited. A comment that somebody changed in
  GitLab stays as it is. Run `patch` again afterwards to set the author.
- A ticket, attachment, milestone, or wiki page that cannot be exported does not
  stop the export, but the command fails, names it, and records the export as
  incomplete in `state/export.yaml`. Preflight warns and `validate`
  reports `FAIL` until an export succeeds.
- A request to Trac or GitLab fails when the server stops answering: after
  30 seconds without a connection, or 2 minutes without a response or without
  any data moving. The error names the server, and the object is recorded as a
  failure that a rerun picks up. There is no limit on the total time, so a large
  attachment can take as long as it needs while data keeps moving. These limits
  cannot be changed.
- GitLab limits how many requests a user can send. By default it allows 300 new
  comments per minute. When GitLab refuses a request because of a limit, the run
  waits as long as GitLab asks and then sends it again. The log says so, and in
  the wizard the running job does too. A refused comment was not created, so none
  is created twice. One request waits at most 5 times and at most one hour in
  total. After that it fails, and the following requests of the same kind fail
  without a wait until GitLab accepts one again. A rerun picks up what failed.
  The parts of the wizard that answer at once, such as the connection tests,
  Preflight, the user check and the patch script, wait at most 10 seconds and
  then show the limit as an error. Try again after the time it names.
- Mapping-file write failures are fatal: they protect against duplicate notes
  or uploads on rerun.
- A partial run can leave the target in a mixed state. Inspect
  `state/migration.yaml`, fix the cause, and rerun; completed objects are
  skipped.
- If a comment's text differs after a new export, a rerun changes the existing
  GitLab note. GitLab then shows that note as edited, and manual edits to it are
  lost.
- Every Trac comment gets its own note, also when one author has several comments
  with the same time or the same text. Older versions kept only one note for
  comments of one author in the same second. A rerun adds the missing notes and
  leaves the existing one as it is. `validate` reports `FAIL` and names each
  comment without a note.
- A rerun does not reopen or close an issue whose state was changed in GitLab
  after the last change in Trac. `validate` warns about the difference. Manual
  edits to the title and description are overwritten.
- With `assign_owners: true`, a rerun assigns the owner when an issue has no assignee and the owner was never
  assigned to it, for example after an import without the setting or once the
  owner has access to the project. Any assignee set or removed in GitLab stays as
  it is.
- A rerun adds missing labels but never removes any, so a label that is no longer
  right has to be removed by hand.
- Closed milestones are reopened briefly while their issues are imported, because
  GitLab only accepts open ones. A rerun closes them again after an interruption.
