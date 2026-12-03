# ADR 0033 — Photo upload

- Status: accepted
- Date: 2026-12-01 (built 2026-12-02)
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

### Writing

`PUT /api/upload?name=…&size=…&modified=…&session=…`, the file as the raw body
(`api/upload.go`, `internal/upload`):

1. Stream to `upload/.incoming/<random>.part` under the Folder, hashing and
   keeping the first bytes. Inside the Folder so the final rename never
   crosses a filesystem; named `.part`, which is not media, so a scan walking
   past indexes nothing in it. Exactly `size` bytes must arrive.
2. The first bytes must be what the extension claims — JPEG, PNG, GIF, WebP,
   an ISO-BMFF `ftyp` for HEIC/HEIF, a QuickTime or MP4 box, WebM's EBML
   header (`upload.MatchesExtension`).
3. A hash already live in `photos`: nothing is placed, the existing photo
   joins the Album, and the answer is 409 with that photo.
4. Resolve the capture day, stamp the mtime, fsync, rename into
   `upload/YYYY/MM/DD/` — one atomic appearance.
5. Index that one file with `memries-indexer --file <key>`: the per-file path,
   no walk, no prune, the last run's failure list untouched
   (`index.Indexer.IndexKeys`). One child at a time; keys that arrive while
   one runs go to the next together. If the file then has no row it is
   removed again and the answer is 422, so an unreadable upload does not sit
   in the library failing every scan. Two copies of the same bytes uploaded
   at once end as one photo and one duplicate.

The request outlives the server's 30-second timeout, like a dry run
(`api.IsUpload`).

### Transport and limits

One PUT per file, three in flight, 2GiB per file, refused when free space is
under twice the file size. `size` travels in the query as well as in
Content-Length because Apache forwards request bodies chunked and the length
is gone by the time the server sees it. nginx in the package already passes
bodies unbuffered and unbounded; Apache's `LimitRequestBody` is lifted for
`/api/upload`; Caddy has no limit. Per-file progress and a per-file error
list, no resume.

| Refusal | Status |
| --- | --- |
| No Folder accepts uploads | 503 |
| Missing session, bad name, short body | 400 |
| Not media, or bytes that disagree with the extension | 415 |
| No length | 411 |
| Over 2GiB | 413 |
| Free space under twice the file | 507 |
| Written, but the indexer could not read it | 422 |
| Already in the library | 409, with the photo |

### The affordance

An upload button beside the theme toggle, in the side rail and the phone
header, and drag-and-drop anywhere in the app, both only while a Folder
accepts uploads. A panel in the corner lists each file with its progress and
its outcome, and stays until closed. English and Dutch copy
([0021](0021-interface-languages.md)). Upload belongs to every reader, so it
is not behind the gear ([0024](0024-admin-area.md)).

### Not in scope

Removing an upload. No HTTP route deletes a photo; a mistaken upload is
removed from disk by someone with shell access and pruned by the next scan.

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
