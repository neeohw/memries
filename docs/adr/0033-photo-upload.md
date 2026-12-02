# ADR 0033 — Photo upload

- Status: proposed — nothing here is built, and the open questions below are
  unanswered
- Date: 2026-12-01
- Would amend: [0004](0004-cursor-paginated-photos.md) (indexing is admin-only
  and never automatic), [0013](0013-admin-managed-sources.md) (a Source is read
  in place and `sources.Registry` is read-only),
  [0020](0020-server-wide-library.md) (Photos name no owner),
  [0024](0024-admin-area.md) (the nav bar is browsing only),
  [0028](0028-yaml-configuration.md) (new configuration keys)

## Context

The ask: **every reader may upload photos**, and the bytes must land inside one
of the folders that already synchronize the library — either an `uploads`
folder under that Folder's root, or a folder named for the upload session the
uploader chooses.

Three facts in the current code decide most of the design, and two of them say
"not possible as written".

**Sources are read-only.** `sources.Registry.Put` returns
`storage.ErrReadOnly` (`apps/backend/internal/sources/registry.go:90`), as does
`storage.WebDAV.Put` (`apps/backend/internal/storage/webdav.go:42`). Only
`storage.Local` can write. So uploads can reach a **local** Folder and never a
WebDAV one.

**Nothing notices a new file.** An Index run is started by an admin pressing
Scan (`apps/backend/internal/api/index.go:42`), and a status read is row
lookups only — no disk walk ([0004](0004-cursor-paginated-photos.md)). A file
written by an upload is invisible until somebody with the gear scans.

**Photos name nobody.** The library is server-wide and `photos` has no owner
column ([0020](0020-server-wide-library.md)). There is no place to record who
uploaded what, and the schema is edited in place pre-release, so adding one
means deleting the catalog and reindexing.

## Gaps in the request, with a proposed default for each

Each gap is something the request does not settle. The default is what will be
built if the answer is "yes, those".

### 1. Which folder receives the upload

Only a local Folder can. Several may exist, and the request does not say which.

**Default.** A new per-Folder admin flag, `accepts_uploads`, settable on local
Folders only. Exactly one Folder carries it. With none set, upload is refused
with a message naming what to do, not a 500.

### 2. Who makes the uploaded file appear

**Default.** The upload handler indexes that one file in process, immediately
after the write, reusing the indexer's per-file path rather than starting a
run. One decode plus the thumbnail ladder is affordable on the board; a full
walk is not. HEIC still needs the `-tags vips` build
([0025](0025-heic-and-the-cgo-build.md)) — the pure Go build accepts the
extension and fails the thumbnails.

### 3. Attribution

**Default.** No new column, so no catalog wipe. Who uploaded survives only in
the path (`uploads/<uploader>/<session>/…`). An `uploaded_by` column is the
alternative and costs a catalog rebuild.

### 4. `auth.mode: none`

In `none` there is no sign-in and everyone is the same admin
([0032](0032-identity-from-a-forward-auth-proxy.md)). "Every user may upload"
there means anybody who can reach the port may write files to the library disk.

**Default.** Upload works in both modes but is off until `uploads.enabled` is
set in `memries.yaml`, so a `none` deployment turns it on knowingly.

### 5. Capture time for uploads

TakenAt falls back to filesystem birth time, then mtime
([0005](0005-capture-time-stable-identity.md)). A browser upload has no birth
time and the written file's mtime is the moment of upload, so every photo
without EXIF — screenshots, messenger copies — lands in the timeline at upload
time instead of when it was taken.

**Default.** The client sends `File.lastModified` and the handler stamps the
written file with it. A guess, but a better one.

### 6. Bytes already in the library

`hash` is unique: one copy of a file in the library. Writing a duplicate first
and indexing after leaves the file on disk with no Photo row — an orphan the
prune pass will not explain.

**Default.** Hash in memory before writing. On a hit, 409 and "already in the
library", with nothing written.

### 7. Removing an upload

`SoftDeletePhoto` exists but is only called by the prune pass when a file has
left the disk (`apps/backend/internal/index/prune.go:29`). No HTTP route
deletes a photo. So a mistaken upload can only be undone by someone with shell
access removing the file and letting the next scan prune the row.

**Default.** Out of scope, stated here rather than discovered later. Letting an
uploader remove their own upload is the obvious follow-up.

### 8. An upload session is invisible as a group

The timeline is ordered by capture date and folders are not shown anywhere in
the interface. A session folder is a fact about the disk; it does not help a
reader find what they just added, which will be scattered across the timeline
by capture date. Albums are the interface's only grouping
([0020](0020-server-wide-library.md)).

**Default.** An upload session also creates an Album named after the session,
owned by the uploader. This is probably the part of the request that the
"folder name for the session" was really asking for.

### 9. The session name is user input used as a filesystem path

It needs: traversal, absolute paths and leading dots refused; slashes removed;
collision with an existing folder resolved; the same name reused on a second
visit rather than duplicated; Unicode and case collisions considered; and a
check against that Folder's exclude regexes
([0020](0020-server-wide-library.md)) — a session folder that matches an
exclude is uploaded and then invisible forever.

**Default.** `uploads/<YYYY-MM-DD> <slug>/`, slug from `[a-z0-9 -]`, 60
characters, `-2` on collision, and a 400 when the resulting path matches an
exclude.

### 10. A half-written file during a scan

An Index run walking while an upload streams can index a partial file.

**Default.** Stream to a temporary directory outside the Folder, fsync, then
rename into place — one atomic appearance.

### 11. Size and transport

Nothing in the request settles: per-file cap, request body cap, one request per
file or a batch, how many in flight, resume, cancel, progress, or what happens
when the disk is full. Video is stored as uploaded and never transcoded
([0029](0029-video.md)), so multi-gigabyte files are real. Caddy in Compose and
the nginx or Apache in front of the `.deb` ([0030](0030-debian-package.md)) both
cap request bodies; nginx's default is 1MB and answers 413.

**Default.** One PUT per file, three in flight, 2GiB per file, refused when
free space is under twice the file size, body limits raised in the Compose
Caddyfile and in the package's server snippet, per-file progress and a per-file
error list, no resume.

### 12. What may be uploaded

**Default.** Exactly what `index.IsMedia` accepts — `.jpg`, `.jpeg`, `.png`,
`.webp`, `.gif`, `.heic`, `.heif` and the video extensions — checked by magic
bytes as well as by extension.

### 13. Where the affordance lives

The nav bar is browsing only and administration hides behind the gear
([0024](0024-admin-area.md)). Upload belongs to every reader, so it is neither.

**Default.** An upload button in the nav bar and drag-and-drop onto the
timeline, with English and Dutch dictionary entries
([0021](0021-interface-languages.md)).

## Consequences if accepted

- `storage.Local` gains a writing caller; `sources.Registry` grows a
  write path for the one Folder that accepts uploads, and
  [0013](0013-admin-managed-sources.md) is rewritten rather than annotated,
  because "a Source is read-only" stops being true.
- [0004](0004-cursor-paginated-photos.md) is amended: indexing one file happens
  without an admin and without a run.
- `uploads.enabled` and the per-Folder flag are new configuration
  ([0028](0028-yaml-configuration.md)).
- A Playwright scenario joins the suite, which is a twenty-minute run and asked
  for before it is started ([0012](0012-e2e-one-suite-two-profiles.md)).

## Open questions

1. **Which Folder** receives uploads — the `accepts_uploads` flag, or a single
   path in `memries.yaml`?
2. **Attribution** — path only, or an `uploaded_by` column and the catalog
   rebuild it costs?
3. Is upload allowed at all under `auth.mode: none`?
4. Does an upload session create an Album (gap 8)?
5. Is removing an upload in scope (gap 7)?
