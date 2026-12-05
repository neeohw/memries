# ADR 0005 — Capture time and stable photo identity

- Status: accepted
- Date: 2026-08-26 (revised 2026-12-01)

## Context

A Photo's place on the timeline is its capture clock, not the day it was
indexed. And a scan has to refresh metadata when EXIF or filesystem times
change without creating a second Photo, or favorites and Album membership
would be lost every time a file was touched.

UI copy may say "memory". The domain word is **Photo**. A date bucket is a
**Timeline Group**, not an Album.

## Decision

### Capture time

`ResolveCaptureTime` writes UTC `taken_at`, wall-clock `taken_at_local`, an
optional `tz_offset`, and `taken_at_source`, in this order:

1. EXIF `DateTimeOriginal` (then digitized, then `DateTime`), with its offset
   when present
2. A date in a WhatsApp file name (`IMG-20240504-WA0001.jpg`,
   `WhatsApp Image 2024-05-04 at 12.34.56.jpeg`), source `filename`: WhatsApp
   strips EXIF from what it saves ([0035](0035-admin-edits-date-and-deletes.md))
3. Filesystem creation / birth time where the OS exposes it, unless it is
   later than the modification time: that is a copy's birth, made when the
   file was copied or uploaded, and the mtime it kept is the better clue
   ([0033](0033-photo-upload.md))
4. File modification time

The timeline and the period headings read
`taken_at_local`, never `taken_at`: the reader thinks in the clock the camera
showed, and a photo taken at 23:00 must not move to the next day because the
server is in another timezone. Weeks are ISO, Monday to Sunday.

### Identity on a rescan

`ResolveIdentity` is path first, then hash:

| Lookup | Action | key |
| --- | --- | --- |
| Storage path matches | Update | existing key, album membership kept |
| Path unknown, hash matches | Relocate | existing key, path refreshed if this Source owns it |
| Neither | Create | content hash |

A scan is not a delete-and-reimport. The content hash stays a unique
fingerprint — one copy of a file in the library
([0020](0020-server-wide-library.md)) — but after the first insert it is no
longer the definition of identity, because the bytes can change while the
photograph does not.

### Two Sources that hold the same photo: the outer one owns it

Sources overlap when one is a folder inside another, which is how a library
grows: a folder is connected, and later the folder above it
([0013](0013-admin-managed-sources.md)). Every file in the inner one is then
reachable under two keys, because a key is `<source id>/<path inside it>` —
`/data/photos` and `/data/photos/2019` name one file twice.

Identity is the hash, so this was never a duplicate photo. What it was
instead is an unsettled one: whichever worker arrived first wrote its own key
as the Original, four of them run at once, and the next scan took it back.
The row was rewritten on every scan and the answer changed between them.

`ownsOriginal` decides it, and **the outer Source wins**. It is the one that
still holds the photo when the inner one is disconnected, so the Original
stays serveable through the change the admin is most likely to make next.
The test is depth rather than the Sources' locations, which the indexer never
sees: a file sits one level further down inside the Source above it, so the
deeper path within its Source is the outer Source's. Two Sources rooted at
the same place have no outer one, and the tie goes to the lower key — any
answer will do as long as it is the same one next scan.

The exception is a path the run no longer finds, which takes the Original
whatever its depth. That is the case Relocate was built for — a file that
moved — and it is also a Source that was disconnected: without it the row
would keep pointing into a Source that is gone, and the prune pass would
delete a photo another Source still holds. A Source that merely failed to
walk does not count as gone, so a sleeping NAS keeps its photos
([0023](0023-scan-progress.md)) rather than handing them over and taking them
back on waking.

Resolving identity and writing the row is serialised per content hash, over a
fixed set of locks, because two Sources hand the same bytes to two workers at
once and both would otherwise find no row and each create one.

### Timestamps on disk

Unix **microseconds in BIGINT**, which sorts correctly, keeps the composite
cursor comparison exact ([0004](0004-cursor-paginated-photos.md)) and leaves
no timezone ambiguity. Negative values are ordinary: scanned film carries
pre-epoch EXIF. `taken_at_local` stays TEXT, because the date filters
substring it.

## Consequences

- Moving a file inside a Source keeps its favorites and albums.
- Re-exporting a photo so its bytes change keeps its identity, as long as the
  path is the same.
- The catalog window is unbounded below. Do not reintroduce a 1970 floor.
- **Connecting a parent folder is safe and reversible.** The photos are
  adopted, not added again, and disconnecting the inner Source afterwards
  leaves them in the library. Overlapping Sources are not refused on the
  form, because adding the folder above one already connected is a thing
  admins do on purpose.
- **An overlapped photo is read twice per scan** — hashed under both keys —
  and skipped the second time. Nothing is written, but the bytes are read,
  which on a network Source is the cost of leaving the overlap allowed.

## Verification

`internal/index/indexer_test.go` indexes one file that two Sources both see,
as a hard link under two keys: the photo is adopted rather than indexed twice
and the parent takes the Original; the answer holds over four scans and when
the Sources are walked in the other order; the child adopts it back when the
parent is disconnected; and an unreachable parent keeps it.
