package exif

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
	"time"

	goexif "github.com/rwcarlsen/goexif/exif"

	"github.com/memries/memries/internal/db"
)

type Result struct {
	TakenAt      time.Time
	TakenAtLocal string
	TZOffset     int
	Orientation  int
	EXIF         db.EXIF
}

// ErrNoEXIF means the file carries no EXIF to read, which is ordinary for a
// PNG or a screenshot and not a reason to fail an index.
var ErrNoEXIF = errors.New("no exif")

// jpegEXIFWindow is how much of a JPEG is searched for a TIFF block when its
// APP1 segment cannot be walked to. EXIF sits at the front of a JPEG, so
// reading the whole frame would be wasted work on a 50MB file.
//
// It is a fallback, not the normal path: a window is the wrong tool for EXIF,
// because an APP1 segment may be 65,537 bytes on its own and sits behind a
// JFIF APP0, so a full one does not fit in any 64KiB of file. A camera that
// writes a big MakerNote and a full-size embedded thumbnail produces exactly
// that, and the segment was then handed to goexif cut short: the decode
// failed, the photo was filed under its file timestamp, and the few files it
// happened to were scattered through the library. jpegEXIFSegment finds the
// whole segment instead.
const jpegEXIFWindow = 64 << 10

// ParseAny reads EXIF from whatever format the bytes turn out to be.
//
// HEIF keeps EXIF in an item that can sit anywhere in the file, including
// past the JPEG window and after the image data, so it gets the whole buffer
// and its own extractor (ADR 0026). The indexer already holds every byte to
// hash it, so passing the full slice costs nothing.
func ParseAny(data []byte) (Result, error) {
	if IsHEIF(data) {
		tiff, ok := ExifFromHEIF(data)
		if !ok {
			return Result{}, ErrNoEXIF
		}
		return Parse(bytes.NewReader(tiff))
	}
	// The EXIF segment in full, however far in it ends. Only its own bytes
	// are passed on, so the size of the frame behind it is irrelevant.
	if seg, ok := jpegEXIFSegment(data); ok {
		return Parse(bytes.NewReader(seg))
	}
	// Not a JPEG this can walk: a bare TIFF block, or a frame whose markers
	// do not parse. Search the front of it, as before.
	window := data
	if len(window) > jpegEXIFWindow {
		window = window[:jpegEXIFWindow]
	}
	return Parse(bytes.NewReader(window))
}

// jpegEXIFSegment returns the EXIF APP1 segment of a JPEG, wrapped in the
// smallest JPEG that holds it, so goexif reads every byte the camera wrote.
//
// The markers are walked rather than searched: each segment says how long it
// is, which is what makes it possible to reach an APP1 that ends past any
// fixed window, and to tell an "Exif\0\0" that begins a segment from the same
// six bytes appearing inside compressed data. The walk stops at the start of
// the image itself, where metadata ends.
func jpegEXIFSegment(data []byte) ([]byte, bool) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, false
	}
	marker := []byte("Exif\x00\x00")
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return nil, false
		}
		kind := data[i+1]
		switch {
		// Padding between segments is legal: 0xFF repeats as a fill byte.
		case kind == 0xFF:
			i++
			continue
		// SOS begins the entropy-coded image, SOI/EOI and the restart
		// markers carry no length. Nothing past here is EXIF.
		case kind == 0xDA || kind == 0xD9 || kind == 0xD8:
			return nil, false
		case kind == 0x01 || (kind >= 0xD0 && kind <= 0xD7):
			i += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		// A segment's length counts its own two bytes, so anything under
		// two is a malformed file rather than an empty segment.
		if size < 2 || i+2+size > len(data) {
			return nil, false
		}
		payload := data[i+4 : i+2+size]
		if kind == 0xE1 && bytes.HasPrefix(payload, marker) {
			out := make([]byte, 0, 2+2+size+2)
			out = append(out, 0xFF, 0xD8)
			out = append(out, data[i:i+2+size]...)
			return append(out, 0xFF, 0xD9), true
		}
		i += 2 + size
	}
	return nil, false
}

// Parse reads EXIF from a JPEG or a bare TIFF block.
func Parse(r io.Reader) (Result, error) {
	// Read once and keep the bytes: goexif does not expose the offset-time
	// tags, so those are taken from the raw IFDs afterwards (ADR 0026).
	buf, err := io.ReadAll(r)
	if err != nil {
		return Result{}, err
	}
	x, err := goexif.Decode(bytes.NewReader(buf))
	// A broken sub-IFD is not a broken file. goexif parses IFD0 and the EXIF
	// sub-IFD first and hands them back whatever happens afterwards, so an
	// error it does not call critical leaves the capture time, the
	// orientation and the camera right there in x — and this used to discard
	// all of it. A Fairphone 4 writes a GPS sub-IFD with a zero-length tag
	// value ("loading GPS sub-IFD: ... zero length tag value"), and those
	// photos were filed under their file timestamps, weeks from when they
	// were taken, while every other photo from the same phone was fine.
	//
	// What is lost with the broken sub-IFD is the sub-IFD: x.LatLong fails
	// and the photo simply has no coordinates.
	if err != nil && (x == nil || goexif.IsCriticalError(err)) {
		return Result{}, err
	}
	res := Result{Orientation: 1}
	res.TakenAtLocal, res.TakenAt, res.TZOffset = readCaptureClock(x, buf)
	if tag, err := x.Get(goexif.Orientation); err == nil {
		// EXIF defines 1 to 8. The Fairphone 4 files that found the sub-IFD
		// bug above write 0, which is not one of them: taken literally it
		// would be stored as the orientation of the photo and mean nothing to
		// anything that reads it. Out of range is "no orientation", which is
		// 1 — the value this starts as.
		if v, err := tag.Int(0); err == nil && v >= 1 && v <= 8 {
			res.Orientation = v
		}
	}
	if tag, err := x.Get(goexif.Model); err == nil {
		s, _ := tag.StringVal()
		res.EXIF.Camera = strings.TrimSpace(s)
	}
	if tag, err := x.Get(goexif.LensModel); err == nil {
		s, _ := tag.StringVal()
		res.EXIF.Lens = strings.TrimSpace(s)
	}
	if tag, err := x.Get(goexif.ISOSpeedRatings); err == nil {
		if v, err := tag.Int(0); err == nil {
			res.EXIF.ISO = v
		}
	}
	if tag, err := x.Get(goexif.FNumber); err == nil {
		if n, d, err := tag.Rat2(0); err == nil && d != 0 {
			res.EXIF.FNum = float64(n) / float64(d)
		}
	}
	if tag, err := x.Get(goexif.ExposureTime); err == nil {
		res.EXIF.Shutter = tag.String()
	}
	if lat, lon, err := x.LatLong(); err == nil && Plausible(lat, lon) {
		res.EXIF.GPS = &db.GPS{Lat: lat, Lon: lon}
	}
	return res, nil
}

func readCaptureClock(x *goexif.Exif, raw []byte) (local string, taken time.Time, offset int) {
	for _, name := range []goexif.FieldName{goexif.DateTimeOriginal, goexif.DateTimeDigitized, goexif.DateTime} {
		tag, err := x.Get(name)
		if err != nil {
			continue
		}
		s, err := tag.StringVal()
		if err != nil {
			continue
		}
		clock, ok := NormalizeExifClock(s)
		if !ok {
			continue
		}
		local = clock
		break
	}
	// goexif registers no FieldName for the offset-time tags, so this lookup
	// never matched and every photo was stored as if shot in UTC. It is kept
	// in case a later goexif learns them, with the raw IFD walk below as the
	// path that actually works today (ADR 0026).
	if tag, err := x.Get("OffsetTimeOriginal"); err == nil {
		if s, err := tag.StringVal(); err == nil {
			if off, ok := ParseTZOffset(strings.TrimSpace(s)); ok {
				offset = off
			}
		}
	}
	if offset == 0 && len(raw) > 0 {
		if tiff, ok := locateTIFF(raw); ok {
			if s, ok := rawOffsetTime(tiff); ok {
				if off, ok := ParseTZOffset(strings.TrimSpace(s)); ok {
					offset = off
				}
			}
		}
	}
	if local != "" {
		taken = UTCFromLocal(local, offset)
	}
	return local, taken, offset
}

// Plausible says a coordinate pair is a place. Android hands an app without
// the location permission a copy whose GPS values are zeroed, denominators
// included: goexif reads those as 0/0, which is NaN, and a zeroed field that
// does parse is 0,0. Neither is where a photo was taken (ADR 0036).
func Plausible(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) {
		return false
	}
	if lat == 0 && lon == 0 {
		return false
	}
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}
