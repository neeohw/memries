# ADR 0026 — Reading a HEIC's capture time, and not rotating it twice

- Status: accepted
- Date: 2026-11-22 (revised 2026-11-25)

## Context

ADR 0025 shipped HEIC indexing and recorded, as a known limitation, that a
HEIC had no capture time: `goexif` reads JPEG and TIFF APP1 only, so a HEIC
fell through `ResolveCaptureTime` to the file's mtime.

That was the wrong call. **Capture-date ordering is the product** — ADR 0005
makes capture time the stable identity and ADR 0019 builds the whole timeline
on it — and the failure is worse than "sorts by file date": a library copied
onto the box in one go gives every HEIC the same mtime, so they collapse onto
the day of the copy. Not a limitation. A bug.

Looking properly turned up two more, both affecting photos that were already
working.

## Decision

### HEIC EXIF is read from the container's Exif item

HEIF does not put EXIF in a leading segment the way JPEG does. `meta` holds an
`iinf` listing the file's items and an `iloc` saying where each lives, and the
item whose type is `Exif` has a payload that is an ordinary TIFF block
(ISO/IEC 23008-12 Annex A): a four-byte count of bytes before the TIFF header,
then usually `Exif\0\0`, then the header.

So `internal/exif/heif.go` parses no EXIF at all. It walks the boxes, finds
that block, and hands it to the same reader JPEG uses. Measured on a real
iPhone XS file: `2026-04-09T19:48:18`, camera `iPhone XS`.

`ParseAny` dispatches on a **sniff of the bytes**, not the extension — a
`.jpg` that is really a HEIC should still get its capture time.

Two things the parser must get right, because it runs over whatever is on the
disk:

- **The whole file, not a window.** EXIF was read from the first 64KB, which
  was wrong for HEIF, where the Exif item can sit after the image data, and
  wrong for JPEG too, though it took longer to notice. The indexer already
  holds every byte to hash it, so HEIF gets the full slice and a JPEG's
  segment is walked to (see below).
- **No panics.** Every box size, item count and extent offset is
  bounds-checked, and box nesting is depth-limited. A truncated or corrupt
  photo must be "no EXIF here", not a dead index run. Tests truncate the
  fixture at every length and flip every byte to three values.

### A JPEG's EXIF segment is walked to, not searched for in a window

"APP1 is at the front" is true and not enough. The segment's length is a
`uint16` that counts itself, so one EXIF segment can be 65,537 bytes; behind a
JFIF APP0 a full one already ends past any 64KB of file. Worse, EXIF need not
be the first APP1: a writer that emits XMP, a Photoshop block or a Ducky
segment ahead of it puts the EXIF segment tens of kilobytes in.

Either way the window held part of a segment, which is not a short read but no
read at all — goexif reports "failed to find exif intro marker" or an
unexpected EOF, `ParseAny` returns an error, and the file is filed under its
filesystem timestamp. This was found by construction rather than in the
library: no photo on the box has metadata that large. It is fixed because the
failure is silent and the fix is smaller than the window was.

So `jpegEXIFSegment` walks the markers — each segment says how long it is —
and hands goexif the EXIF segment wrapped in the smallest JPEG that holds it.
Nothing is truncated, the frame behind it is never read, and the six bytes
that mark EXIF cannot be matched inside compressed data, which a search of a
window could do. The window constant stays as the fallback for a bare TIFF
block or a frame whose markers do not parse.

### A broken sub-IFD loses the sub-IFD, not the photo

Two photos out of thousands were filed weeks from when they were taken, under
their file timestamps. They are Fairphone 4 JPEGs with a 590-byte EXIF
segment, a good `DateTimeOriginal`, `OffsetTimeOriginal` of `+02:00` — and a
GPS sub-IFD holding one entry of zero length. goexif refuses that with
`loading GPS sub-IFD: ... zero length tag value`.

But it refuses it *afterwards*. goexif parses IFD0 and the EXIF sub-IFD first
and returns them along with the error, and it says which kind of error it is:
`IsCriticalError` is false for a sub-IFD that would not load. `Parse` treated
every error as fatal and threw the capture time away with the coordinates.

So an error that goexif does not call critical is no longer fatal, as long as
it handed something back: the photo keeps its time, its orientation and its
camera, and what is lost is the sub-IFD that was broken — those two have no
coordinates. A corrupt file with nothing readable in it is still an error.

The same files write an EXIF orientation of `0`, which the standard does not
define (1 to 8). Out of range now reads as 1 rather than being stored as a
number nothing downstream can act on.

Byte order was the first suspicion, because these two were the library's only
big-endian files. It is not the cause: the walk of the raw IFDs reads either
order, and a little-endian file with the same broken sub-IFD fails
identically. Worth recording, so the next person does not start there.

### The offset-time tags are read from the raw IFDs

`readCaptureClock` asked goexif for `OffsetTimeOriginal`. goexif registers no
field name for it — the tag arrived with EXIF 2.31 in 2016 and the library
predates it — so the lookup silently never matched and **every photo in the
library was stored as if shot in UTC**, JPEG as much as HEIC.

The iPhone file carries `+02:00` in all three of 0x9010, 0x9011 and 0x9012.
Rather than fork goexif for three tags, `internal/exif/offsettime.go` walks
the raw IFDs for them, preferring the one that belongs to DateTimeOriginal
since that is the timestamp the timeline reads. Everything else still comes
from goexif.

This only moves `TakenAt`, the UTC instant; `taken_at_local` was already
right, which is why nothing looked wrong. Ordering stayed self-consistent
because *every* photo was equally wrong — and would have skewed the moment one
photo got a correct offset. An older camera that writes no offset at all, like
the Sony ILCE-5000 in this library, is unaffected and correct.

### HEIF rotation is applied by the decoder, so we must not apply it again

HEIF records rotation **twice**: in the container's `irot` box and in the EXIF
orientation tag, saying the same thing. libheif applies `irot` while decoding,
and `no_rotate` on `vips_thumbnail_buffer` only suppresses libvips' own
EXIF autorotation — not `irot`.

So libvips handed over an already-upright image and this package rotated it
again. Measured on the same iPhone file: decoded 3024x4032, then turned into
4032x3024. **Every portrait HEIC would have been sideways in the timeline.**

For HEIF the decoder's output is final, whatever the EXIF says. JPEG is
untouched: it has no `irot`, and both backends still apply the tag there, so
they continue to agree.

`Photo.Orientation` still records what the file said rather than what remains
to be applied. The renderer is the single place that decides rotation, and
that stays true as long as nothing else reads the field — nothing does today.

### The EXIF angle rides along on the image, so every rung must refuse it

The fix above was half of it. The ladder derives each rung below the top one
from the rung above (`render`'s `chained`, for any source at least twice the
largest size), and `vips_thumbnail_image` was called without `no_rotate` —
because its input had already been uprighted by this package, so there looked
to be nothing left to apply.

There was. libvips reads the file's orientation into `VIPS_META_ORIENTATION`,
and that field survives `vips_rot` and `vips_image_copy_memory` like any other
metadata. So the lower rungs were autorotated a second time: **the 1024 was
correct and the 512 and 256 came out sideways** — which are the two the
timeline shows at month and year level, while week level reads the 1024 and
looked fine. Measured on a 2560x1440 fixture with orientation 8: 1024 portrait,
512 `512x288`, 256 `256x144`. A real library reported it as "a lot of
thumbnails turned 90 degrees"; the matching row said portrait, because
`Result.Width/Height` come from the file header plus `swapsAxes` and are the
transpose whether or not a pixel was turned.

So `thumb_from_image` passes `no_rotate` too, and `upright` now clears the
angle with `vips_autorot_remove_angle` before returning. Either alone fixes
this instance; both together mean an image that has left `upright` carries no
pending rotation at all, and nothing downstream has to remember to ask.

This reaches HEIF as well, for a different reason: there the angle is left on
the image *and* deliberately not applied, so a source large enough to chain
had its lower rungs turned by metadata the decoder had already honoured.

## Consequences

- HEIC photos sort by when they were taken. Existing rows were indexed before
  this, so the catalog needs `make db-clear` and a reindex.
- `TakenAt` changes for every photo whose file records an offset, since it was
  previously stored as UTC. Same reindex covers it.
- The HEIF parser is ours to maintain. It is confined to finding one byte
  range, which is the smallest version of that job.
- The orientation fix can only be checked where libvips exists:
  `internal/thumb/orientation_vips_test.go` is `//go:build vips` and takes a
  real HEIC from `MEMRIES_HEIC_SAMPLE`, since the shape of the bug needs a
  portrait photo from a real camera. The fixtures in the repo are synthetic
  and carry no personal data.
- **A fixture whose orientation is only an argument cannot see a second
  rotation.** The JPEG test passed `photoJPEG` bytes with no EXIF at all and
  asserted only `Result.Width/Height`, so it was blind twice over: libvips had
  no angle to re-apply, and the reported dims are right either way.
  `jpegWithOrientation` now splices a minimal APP1 carrying the tag, the test
  runs both ladder shapes, and it asserts the pixels of every rung on disk.
- **The fix does not repair what is already written.** `record` re-renders a
  thumb only when its file is *missing*, so a sideways one is protected by its
  own existence. Deleting the thumb directories of the rows whose orientation
  swaps axes and running a plain scan repairs exactly those photos, which is a
  small fraction of a library; `indexer --force` repairs everything at the cost
  of re-rendering all of it.
- Still not read from a HEIC: nothing. Camera, lens, ISO, aperture, shutter
  and GPS all come through the same TIFF block.
