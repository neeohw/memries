# ADR 0035 — An admin corrects a date and deletes a photo

- Status: accepted
- Date: 2026-12-04
- Code: `internal/library`, `api/edits.go`, `index/capture.go`
  (`captureFromName`), `components/EditDialogs.tsx`, `components/TrashView.tsx`
- Amends: [0005](0005-capture-time-stable-identity.md) (capture time),
  [0013](0013-admin-managed-sources.md) (a Source is read in place),
  [0033](0033-photo-upload.md) (removing an upload was out of scope)

## Context

WhatsApp strips EXIF from every photo and video it forwards, so a saved
WhatsApp file reaches the library with nothing but a file time, which is the
day it was saved, not the day it was taken. The timeline then files it under
the wrong day, and nothing in the interface could correct that.

Nor could anything remove a photo: a mistaken upload, a screenshot, a blurred
duplicate sat in the library until someone with a shell deleted the file and
a scan pruned it ([0033](0033-photo-upload.md)).

Both change files, not only the catalog. The files on disk are the library
and the catalog is a cache of them ([0020](0020-server-wide-library.md)); a
correction that lived only in the catalog would be lost the day the catalog
is rebuilt, and a deletion that left the file would come back with the next
scan.

## Decision

### 1. WhatsApp's own names say the date

WhatsApp names what it saves after the day it arrived:

```
IMG-20240504-WA0001.jpg          VID-20240504-WA0003.mp4
WhatsApp Image 2024-05-04 at 12.34.56.jpeg
WhatsApp Video 2024-05-04 at 12.34.56.mp4
```

The resolution order in [0005](0005-capture-time-stable-identity.md) gains a
step between the media's own tags and the file times: a name of one of these
shapes gives the date, and the second shape the time as well. The first shape
has no time; it takes the file's mtime when that falls on the same day, and
noon otherwise, so a photo never lands on a neighbouring day through a
timezone. Its `taken_at_source` is `filename`. An offset is not known and is
recorded as 0, like a file time.

The same rule files an upload into `upload/YYYY/MM/DD/`, so a forwarded photo
uploaded from the phone lands under the day it was received.

A file indexed before this keeps its date until the next scan that reads it:
a scan with **Force** re-resolves every file.

### 2. An admin corrects the date, in the file

On the viewer, an admin opens *Edit date* and enters a date and a time — the
wall clock, which is what the timeline shows. The server writes it into the
file itself with `exiftool`:

| Kind | Tags written |
| --- | --- |
| JPEG, HEIC/HEIF, PNG, WebP | `DateTimeOriginal`, `CreateDate`; `OffsetTimeOriginal` when the photo's offset is known |
| MP4, MOV | `QuickTime:CreateDate` and `MediaCreateDate` in UTC, as the format requires; `Keys:CreationDate` with the offset |
| GIF, WebM | refused: neither has a tag both `exiftool` writes and the indexer reads |

Then it sets the file's mtime to the same instant and indexes that one file
again through the indexer child, as an upload is indexed
([0033](0033-photo-upload.md)). The photo keeps its key, favorites and Albums:
identity is the path first ([0005](0005-capture-time-stable-identity.md)),
and the new hash replaces the old on the same row.

`exiftool -overwrite_original` writes a temporary file beside the original and
renames it over, so a failure half-way leaves the original as it was.
The offset kept is the photo's own: a correction moves the clock, not the
zone. The file stays where it is: an upload filed under the wrong day keeps
its `upload/YYYY/MM/DD/` path, and the timeline goes by the date, not the
folder.

`exiftool` becomes a dependency of the package and the image
(`libimage-exiftool-perl`). Without it the server says so once at startup and
the action is refused with 503.

### 3. Deleted items, emptied after 60 days

An admin deletes a photo from the viewer or a selection, after a confirmation
that says how many and that they can be restored for 60 days.

- **The file moves** to `.memries-trash/` at the root of its Folder, under its
  path there, with the time it was deleted in a catalog row
  (`trash`: photo key, the path it came from, the path it is at, when). A
  rename, never a copy: the trash is on the same filesystem, which is why it
  is in the Folder and not in the server's state directory.
- **The photo leaves the library at once:** it is soft-deleted as a pruned
  photo is, so the timeline, Albums and counts stop showing it. Its row,
  favorites and Album membership stay until the trash is emptied.
- **No scan walks into it.** A directory named `.memries-trash` is skipped at
  any depth, the way an exclude is, so a Folder inside another never indexes
  the other's trash.
- **Deleted items** is a tile on the Folders page behind the gear
  ([0024](0024-admin-area.md)), drawn like an Album's card. It opens a grid
  like an Album's, where a tap selects rather than opens, because the file
  has left its Folder. *Select all*, *Restore* and *Delete now* act on the
  selection, one item per request in turn. The page says when the oldest
  item goes. Restore moves the
  file back to its path — refusing if something now lives there — and indexes
  it, which brings the row back with its key, favorites and Albums.
- **After 60 days** the file is removed from disk, then its thumbnails and
  its row. The server looks once an hour and when it starts. *Delete now* on
  the page does the same for the selected items at once, after a second
  confirmation.

A photo in a WebDAV Folder cannot be moved — the backend is read-only — so it
cannot be deleted or re-dated from here. The server's user must be able to
write the Folder, as for uploads. Either way the photo is refused on its own
(409, or `refused` in a batch delete's answer), the dialog says how many could
not be deleted, and nothing moves.

### Who

Both are admin actions, under `/api/admin`: correcting a date rewrites a file,
and deleting removes one from every reader's library
([0020](0020-server-wide-library.md)). Under `auth.mode: none` everyone is the
admin ([0032](0032-identity-from-a-forward-auth-proxy.md)).

## Consequences

- Sources are written by more than the upload service: the date edit rewrites
  originals, and the trash moves them. Folders the server's user cannot write
  are refused one file at a time rather than up front.
- `taken_at_source` gains `filename`.
- `trash` arrives by migration `0005`.
- `exiftool` is a runtime dependency next to ffmpeg.
