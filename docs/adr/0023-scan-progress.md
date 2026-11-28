# ADR 0023 — Live scan progress on the Folders page

- Status: accepted
- Date: 2026-11-20

## Context

Pressing **Scan now** replied "Scan queued." and then nothing. On a 12k-photo
library the work runs for minutes, so the page said a job had started and left
no way to tell whether it was still going, had finished, or had died.

The data already existed: `index.Status` carries discovered, processed,
indexed, skipped and failed, and the client already polls it at 750ms while a
job runs. Only the Folders page did not show it.

## Decision

### One panel for the page, not one per card

The coordinator runs **one job for the whole library**
([0020](0020-server-wide-library.md)), not one per folder. A scan started from
one card reports on all of them, so progress belongs at the top of the page.
Putting it on the card whose button was pressed would imply a per-folder job
that does not exist.

### Indeterminate until there is a denominator

Discovery walks the tree before it knows the total, so `discovered` is 0 for
the first stretch of a large scan. A bar pinned at 0% for minutes reads as
stuck, so until there is a denominator the bar shows a short fixed fill, omits
the percentage, and `aria-valuenow` is left off — which is how a progressbar
says "indeterminate" rather than "zero".

Counts go through `Intl.NumberFormat`, so 12k files reads as `12,000` or
`12.000` by language ([0021](0021-interface-languages.md)).

### The line is a live region

A scan runs for minutes. A screen reader that announced "Scanning" once and
then nothing learns no more than a frozen bar, so the counting line is
`role="status"` with `aria-live="polite"`: it announces as the numbers climb,
without interrupting.

### Finished says what happened

On completion the panel stops being a bar and becomes a summary — how many
photos were added, how many were unchanged, and how many files could not be
read, pluralised properly. A failure shows the **server's** message, which
knows it was a permission error, and falls back to its own wording only when
there is none.

### The failed count names the files, on request

"2 files could not be read" with no way to learn which two is a dead end: the
count is on screen and the paths are on the server's disk, where only an admin
with a shell can see them. The line now carries an **info button** that expands
the list — each path, and the reason it was refused.

The list is persisted, because the question is asked after the run has
finished. `index_failures` holds one row per unreadable path, written by the
indexer as it goes and **cleared by the next run before it starts**, so what is
in it always describes the most recent attempt. That bounds it without a
retention policy, and lets `path` be the primary key — a file fails at most
once in a run.

It is a **new migration file** rather than an edit to `0001_init.sql`. Additive,
so it applies to an existing catalog without a backfill and without the
delete-and-reindex that editing the schema in place costs
([0020](0020-server-wide-library.md)) — nobody should reindex 11,000 photos to
gain an empty table.

Two caps, because a run that cannot read anything should not spend the card
saying so: 200 rows, and 400 characters of each message. Past the first the
indexer stops writing and logs once that it has. A run where thousands of files
fail has one problem, not thousands.

**A folder that could not be walked is recorded too, as `kind: "source"`.** It
is counted in `failed` beside the files — which is why "2 files could not be
read" can mean one file and one unreachable NAS — and the list says which it
was, since those are not the same news.

`GET /api/index/failures` is **admin-only**, like starting and stopping a run:
it names paths on the server's disk and why each was refused, which is the
folder configuration's business rather than a reader's.

The list is fetched when the button is pressed, not alongside the status the
page polls every 750ms. And `ScanProgress` takes it as a prop rather than
calling the hook itself, like `status` before it: the component renders what it
is handed, which is what keeps it testable without a query client.

### Two bugs found on the way

`indexStatusCopy` returned hard-coded English, so the first-run indexing
screen never translated its main line — missed by the ADR 0021 sweep because
the string lived in `lib/`, not in a component. It now takes the translator.

`SourcesView` had the same problem in six places (the intro paragraph, the add
button, loading and error lines, a fieldset legend, a placeholder), because
`t` was already a loop variable in that file and the sweep aliased it to `tr`
without catching every site. Also fixed: the intro still described photos
appearing "in their owner's Memories", which ADR 0020 removed when the library
became shared.

## Consequences

- The Folders page needs the index status passed in; it is already in `App`
  for the timeline, so no new query.
- `indexStatusCopy` takes a translator, so it cannot be called from a module
  without one.
- Progress is counts, not a per-file log. What a scan **would** change —
  above all the photos an exclude pattern would remove — is a dry run, which
  is `docs/todos/p2-scan-dry-run.md` and not this change.
