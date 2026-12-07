# ADR 0033 — Photo upload

- Status: accepted
- Date: 2026-12-01 (built 2026-12-02, resumable 2026-12-04)
- Amends: [0004](0004-cursor-paginated-photos.md) (indexing is admin-only and
  never automatic), [0005](0005-capture-time-stable-identity.md) (birth time of
  a copy), [0013](0013-admin-managed-sources.md) (a Source is read in place),
  [0024](0024-admin-area.md) (what sits beside the nav)

## Context

Every reader may upload photos, and the bytes land inside a Folder that
already feeds the library, so the files on disk stay the library and the
catalog stays a cache of them.

Three facts shaped the design. Only `storage.Local` can write — WebDAV is
read-only — so uploads reach a **local** Folder and never a WebDAV one.
Nothing notices a new file: an Index run is an admin pressing Scan
([0004](0004-cursor-paginated-photos.md)). And the server never decodes an
image itself; indexing happens in the `memries-indexer` child
([0004](0004-cursor-paginated-photos.md)).

## Decision

### The receiving Folder

A per-Folder admin flag, `accept_uploads`, on local Folders only, set with a
checkbox on the Folder form. Exactly one Folder carries it: saving it on one
clears it on every other, in the same transaction (`db/sources.go`). It is the
only switch — no Folder flagged means upload is off, and the upload button is
not shown. There is no `memries.yaml` key for it.

The flag is refused when the Folder's excludes would hide `upload/` or its
day directories, because everything uploaded would be written and never
indexed (`sources.acceptsUploads`).

### Where the file lands

```
<folder root>/upload/2026/05/04/IMG_1234.jpg
```

`upload/` and the date directories are created on demand. The date is the
`taken_at_local` calendar day — the day the timeline shows it under
([0005](0005-capture-time-stable-identity.md)) — so the disk and the interface
agree. It is resolved before the file is placed, the way the indexer will
resolve it: EXIF, or a video's own tags through ffprobe, then the browser's
`File.lastModified`. The written file's mtime is stamped with that same
`lastModified`, so a later full scan files a photo without EXIF under the same
day.

An upload has no birth time of its own — the copy is born when it is written —
and birth time outranks mtime. On Linux, the box, there is none to read. On a
filesystem that has one, a birth time later than the mtime is now taken as a
copy's and ignored ([0005](0005-capture-time-stable-identity.md)).

The file name is the uploaded name reduced to a base name: no directory part,
no leading dots, no control characters, at most 120 bytes, an extension
`index.IsMedia` accepts (`upload.CleanName`). A different file of the same
name already in that day gets `-2`, `-3`, … before the extension, chosen and
renamed into under one lock. No other user input becomes a path.

### Who uploaded

Not recorded. Neither the path nor `photos` names the uploader. The only trace
is the uploader's *Last upload* Album, which their next upload replaces.

### The *Last upload* Album

Each reader has one Album named **Last upload**, created on their first
upload and marked by `albums.upload_session`, not by its name — renaming it,
or naming another Album the same, confuses nothing. One upload session — one
drop or one file-picker selection — carries a session id on every request.
The first request of a new id empties the Album, moves it to the top of the
list, and takes the id; every file of the session is added. A file refused as
already in the library is still added, since the reader did choose it. Under
`auth.mode: none` everyone is the same admin, so there is one shared *Last
upload* ([0032](0032-identity-from-a-forward-auth-proxy.md)).

The timeline scatters a session by capture date and folders are shown
nowhere, so this Album is how a reader finds what they just added.

### `auth.mode: none`

Upload is allowed. In `none` anybody who can reach the port may then write
files to the library disk; ticking `accept_uploads` is the decision to allow
that.

### Writing: begun once, sent in chunks

A phone browser freezes a tab it has put in the background and kills it
when memory runs short. Over plain HTTP, which is how the box is reached,
nothing keeps an upload alive behind the browser's back: wake lock, service
workers and Background Fetch all need a secure context. So an upload is
built to be **interrupted and continued** rather than to survive:

| Request | Does |
| --- | --- |
| `POST /api/uploads` `{name, size, modified, session}` | Every check that needs no bytes; starts the session's Album; 201 `{id, offset: 0, size}` |
| `PATCH /api/uploads/{id}?offset=…&length=…` | Appends one chunk at `offset`; 200 `{id, offset, size}`, or the finished file's answer on the last byte |
| `GET /api/uploads/{id}` | How far it got: `{id, offset, size}` |
| `DELETE /api/uploads/{id}` | Drops it and what it received |

The server side (`internal/upload/resumable.go`):

1. The bytes so far are `upload/.incoming/<id>.part` under the Folder —
   inside it, so the final rename never crosses a filesystem; named `.part`,
   not media, so a scan walking past indexes nothing. Beside it, `<id>.json`
   records who is sending what, the length received, the first bytes, and
   the SHA-256 **state** after them. Finishing never reads the file again,
   and a restarted server picks an upload up where it was.
2. A chunk is appended only at the offset the record holds; any other is 409
   with the right one. Whatever part of a chunk arrives is kept, even when
   the connection drops in the middle of it. A crash between writing and
   saving the record leaves bytes the hash has not seen; they are cut back
   before the next append.
3. One lock per upload id, so two requests for the same upload cannot both
   write; uploads do not wait on each other. An id is 32 lowercase hex
   characters or it is not looked up; another reader's id is 404, like one
   that does not exist.
4. An upload nobody has added to for 48 hours is removed, when the next one
   begins.

On the last byte the file is finished:

1. Its first bytes must be what the extension claims — JPEG, PNG, GIF, WebP,
   an ISO-BMFF `ftyp` for HEIC/HEIF, a QuickTime or MP4 box, WebM's EBML
   header (`upload.MatchesExtension`).
2. A hash already live in `photos`: nothing is placed, the existing photo
   joins the Album, and the answer is 200 with that photo and
   `duplicate: true`. The same goes for a live photo with the same
   fingerprint, which is the same picture with other metadata, unless this
   upload records a location that an uploaded copy lacks. Then the upload is
   placed and the copy goes to the deleted items
   ([0036](0036-one-photo-whatever-its-metadata.md)).
3. Resolve the capture day, stamp the mtime, fsync, rename into
   `upload/YYYY/MM/DD/` — one atomic appearance.
4. Index that one file with `memries-indexer --file <key>`: the per-file path,
   no walk, no prune, the last run's failure list untouched
   (`index.Indexer.IndexKeys`). One child at a time; keys that arrive while
   one runs go to the next together. If the file then has no row it is
   removed again and the answer is 422, so an unreadable upload does not sit
   in the library failing every scan. Two copies of the same bytes uploaded
   at once end as one photo and one duplicate.

`PUT /api/upload?name=…&size=…&modified=…&session=…`, the whole file as the
body, is the same thing in one request — begin, one append, cancel on
failure — for a script or a client that cannot resume. Chunks and the
one-shot upload outlive the server's 30-second timeout, like a dry run
(`api.IsUpload`).

The browser (`lib/upload.ts`, `hooks/useUploads.tsx`):

- 4 MiB chunks, three files at once. No answer, or a proxy's 502/504 while
  the box restarts, is a **pause**: the row says so, and it tries again after
  a growing wait of up to 30 seconds — or as soon as the tab is back in front
  or the network returns. Then it sends from the offset the server reports.
  Only a refusal that asking again will not change ends a file.
- An upload's id, session, name, size and modification time are kept in
  `localStorage` from the moment it begins. A File cannot be kept: copying a
  two-gigabyte video into browser storage to outlive a killed tab would cost
  the phone the space twice. So the next visit lists what was cut off as
  *interrupted*, and picking the same file again — matched on name, size and
  modification time — continues it from where the server got to.
- Each row can be stopped, which cancels it on the server too.

### Transport and limits

2GiB per file, refused at begin when free space is under twice the file
size. `size` and `length` travel in the request as well as in Content-Length
because Apache forwards request bodies chunked and the length is gone by the
time the server sees it. nginx in the package already passes bodies
unbuffered and unbounded; Apache's `LimitRequestBody` is lifted for
`/api/upload`; Caddy has no limit.

| Answer | Status |
| --- | --- |
| Added | 201, with the photo and its path |
| Already in the library | 200, with the photo and `duplicate: true` |
| Chunk at the wrong offset | 409, with the offset to send from |
| No such upload (finished, cancelled, expired, someone else's) | 404 |
| No Folder accepts uploads | 503 |
| Missing session, bad name, short body, chunk past the end | 400 |
| Not media, or bytes that disagree with the extension | 415 |
| No length | 411 |
| Over 2GiB | 413 |
| Free space under twice the file | 507 |
| Written, but the indexer could not read it | 422 |

### The affordance

An upload button beside the theme toggle, in the side rail and the phone
header, and drag-and-drop anywhere in the app, both only while a Folder
accepts uploads. A panel in the corner lists each file with its progress, a
pause or its outcome, and stays until closed. English and Dutch copy
([0021](0021-interface-languages.md)). Upload belongs to every reader, so it
is not behind the gear ([0024](0024-admin-area.md)).

### Not in scope

Removing an upload as the reader who sent it. An admin deletes it like any
other photo, to the deleted items
([0035](0035-admin-edits-date-and-deletes.md)).

## Consequences

- A Source is no longer only read: the upload Folder is written to, by the
  upload service, on its own filesystem path. `sources.Registry` itself stays
  read-only as a `storage.Storage`; it only names the Folder
  (`Registry.UploadFolder`).
- One file is indexed without an admin and without a run
  ([0004](0004-cursor-paginated-photos.md)).
- `sources.accept_uploads` and `albums.upload_session` arrive by migration
  `0004`; an existing catalog upgrades on start
  ([0014](0014-pluggable-sql-store.md)).
- The server needs `ffprobe` to file a video by its own date; without it a
  video is filed by `lastModified`, and the indexer still reads its tags.
- No Playwright scenario covers upload yet
  ([0012](0012-e2e-one-suite-two-profiles.md)).
