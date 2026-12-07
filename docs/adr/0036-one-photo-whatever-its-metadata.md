# ADR 0036 — One photo, whatever its metadata says

- Status: accepted
- Date: 2026-12-07
- Code: `internal/fingerprint`, `index/indexer.go` (`gatherPhoto`,
  `hashStream`, the skip check in `indexOne`), `upload/upload.go` (`finish`,
  `describe`, `supersede`), `db/photos.go` (`GetPhotoByFingerprint`,
  `MovePhotoMemberships`), `exif.Plausible`, `video.Info.Located`, migration
  `0006_fingerprint.sql`
- Amends: [0033](0033-photo-upload.md) (what counts as a duplicate upload),
  [0034](0034-android-sync-app.md) (what `known` cannot see)

## Context

A photo's identity is the SHA-256 of its file. That made one photo two when
the same picture reached the library through two routes:

```
upload/2026/10/25/32945.jpg                     browser on the phone
upload/2026/10/25/PXL_20261025_142610572.jpg    sync app
```

Same size, same pixels, different hashes. Android shows a photo's location
only to an app that holds `ACCESS_MEDIA_LOCATION`. Any other app, a browser's
file picker included, gets a copy with the GPS bytes overwritten with zeros
in place. The length stays the same and the hash changes. The browser's copy
is named after its MediaStore id. The sync app asks for the original
([0034](0034-android-sync-app.md)), and that keeps the location. Videos get
the same treatment: the location in `moov/udta` is zeroed, and the picture and
sound in `mdat` are untouched.

## Decision

### A second hash, of what the file shows

`photos.fingerprint` hashes a file with its metadata left out:

- **JPEG**: every segment except APP0–APP15 and comments. EXIF, GPS and XMP
  live in APP1. The tables, the frame header and the whole scan are hashed,
  so one fingerprint means one image.
- **MP4, MOV, M4V**: the payload of every top-level `mdat` box.
- **Everything else**: none. HEIC keeps its EXIF inside `mdat`, so the MP4
  rule would not leave it out. PNG, WebP and GIF from a phone carry no
  location to redact.

It is computed without decoding anything, in the same read the content hash
already makes (`hashStream` tees one stream into both). It is not the
identity: the key stays the content hash. It only answers "is this one
already here under other metadata".

A fingerprint does not catch a re-encoded copy, such as a messaging app's
recompressed photo or a trimmed and re-exported video. That needs similarity
matching, which can be wrong, and is out of scope. One false match is
possible: a video trimmed only through its edit list keeps its `mdat`, so it
counts as its own original.

### Uploads compare it; the copy with a location wins

On arrival, after the content hash finds nothing, `finish` looks for a live
photo with the same fingerprint:

| library's copy | upload | outcome |
| --- | --- | --- |
| has a location | either | duplicate, as for equal bytes |
| has none | has none | duplicate |
| has none, is in another Folder | has one | duplicate: a Folder the admin manages is never touched by an upload |
| has none, is an upload | has one | the upload is placed; the copy's Albums and hearts move to it, and the copy goes to the deleted items |

The last row is the one this ADR is for: the browser's copy came first, and
the sync app's original replaces it. The copy goes through the same delete as
an admin's ([0035](0035-admin-edits-date-and-deletes.md)), so it stays
restorable for 60 days. If moving it fails, the upload stands and the copy
stays as a duplicate: an extra copy is better than a lost one.

"Has a location" is a plausible coordinate pair. Zeroed GPS values are
rationals of 0/0, which goexif reads as NaN, or they read as 0,0. Neither
counts, and the EXIF reader no longer stores either (`exif.Plausible`). A
clip's location is now read too: ffprobe's `location` tag (Android's `©xyz`)
or the QuickTime ISO 6709 key.

Scans do not merge on fingerprints. A Folder is a mirror of a disk, and two
files on disk are two rows, whatever they show.

### Existing catalogs

Migration 0006 adds the column, empty. A scan reads every row that should have
a fingerprint and does not, once, even when its size and mtime are unchanged.
After that it skips the row as before. That one scan reads every JPEG and clip
in full, and makes each clip's poster frame again. It is slower than a normal
scan, the same as a first one.

Pairs already in the library stay as they are: nothing compares existing rows
with each other. An admin deletes the location-less copies by hand.

### The phone's `known`

`known` still compares whole-file hashes. Computing a fingerprint on the phone
would mean parsing every file there as well. A fingerprint match costs one
upload, and then the server recognises it on arrival.
