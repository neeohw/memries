package exif

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// jpegWithBigEXIF builds a JPEG whose EXIF carries DateTimeOriginal plus a
// MakerNote of padTo bytes, behind a JFIF APP0 — the shape a camera writes
// when it embeds a full-size thumbnail. order is the TIFF block's byte order.
func jpegWithBigEXIF(order binary.ByteOrder, datetime, offset string, padTo int) []byte {
	put16 := func(b []byte, v uint16) { order.PutUint16(b, v) }
	put32 := func(b []byte, v uint32) { order.PutUint32(b, v) }
	magic := []byte("II\x2a\x00")
	if order == binary.BigEndian {
		magic = []byte("MM\x00\x2a")
	}
	head := make([]byte, 8)
	copy(head, magic)
	put32(head[4:], 8)

	// IFD0 points at the EXIF sub-IFD, which holds the capture time, its UTC
	// offset, and the padding, in that order.
	ifd0 := make([]byte, 2+12+4)
	put16(ifd0, 1)
	put16(ifd0[2:], tagExifIFD)
	put16(ifd0[4:], 4)
	put32(ifd0[6:], 1)
	exifOff := uint32(8 + len(ifd0))
	put32(ifd0[10:], exifOff)

	taken := append([]byte(datetime), 0)
	tz := append([]byte(offset), 0)
	pad := bytes.Repeat([]byte{'x'}, padTo)

	sub := make([]byte, 2+12*3+4)
	put16(sub, 3)
	dataOff := exifOff + uint32(len(sub))
	entry := func(i int, tag uint16, n, at uint32) {
		e := 2 + i*12
		put16(sub[e:], tag)
		put16(sub[e+2:], typeASCII)
		put32(sub[e+4:], n)
		put32(sub[e+8:], at)
	}
	entry(0, 0x9003, uint32(len(taken)), dataOff) // DateTimeOriginal
	entry(1, tagOffsetTimeOriginal, uint32(len(tz)), dataOff+uint32(len(taken)))
	// The padding last, so the tags the indexer needs sit early and only the
	// segment's tail crosses the old window.
	entry(2, 0x927C, uint32(len(pad)), dataOff+uint32(len(taken)+len(tz)))

	tiff := append(head, ifd0...)
	tiff = append(tiff, sub...)
	tiff = append(tiff, taken...)
	tiff = append(tiff, tz...)
	tiff = append(tiff, pad...)

	body := append(append([]byte{}, "Exif\x00\x00"...), tiff...)
	// An APP1 segment's length is a uint16 that counts itself, so this is the
	// most EXIF a JPEG can hold at all. A test that asked for more would be
	// writing a file no camera could.
	if 2+len(body) > 0xFFFF {
		panic("EXIF segment too big for a JPEG")
	}
	app1 := make([]byte, 4+len(body))
	app1[0], app1[1] = 0xFF, 0xE1
	binary.BigEndian.PutUint16(app1[2:], uint16(2+len(body)))
	copy(app1[4:], body)

	app0 := []byte{0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	out := append([]byte{0xFF, 0xD8}, app0...)
	out = append(out, app1...)
	// A scan segment, so the walk has an end to stop at, then the image data
	// a search for "Exif\0\0" could otherwise wander into.
	out = append(out, 0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00)
	out = append(out, bytes.Repeat([]byte{0x7F}, 4096)...)
	return append(out, 0xFF, 0xD9)
}

// The bug these two photos found: a camera's EXIF segment can be 65,537 bytes
// on its own, so behind a JFIF APP0 a full one ends past any 64KiB window.
// Cut short, the decode failed outright and the photo was filed under its
// file timestamp — a date years from when it was taken, for a handful of
// files scattered through a library.
func TestParseAnyReadsAnEXIFSegmentPastTheOldWindow(t *testing.T) {
	for _, order := range []struct {
		name string
		o    binary.ByteOrder
	}{{"little endian", binary.LittleEndian}, {"big endian", binary.BigEndian}} {
		for _, pad := range []int{1, 30000, 65000, 65430} {
			jpeg := jpegWithBigEXIF(order.o, "2026:09:21 16:23:36", "+02:00", pad)
			res, err := ParseAny(jpeg)
			if err != nil {
				t.Errorf("%s pad=%d (%d bytes): %v", order.name, pad, len(jpeg), err)
				continue
			}
			if res.TakenAtLocal != "2026-09-21T16:23:36" {
				t.Errorf("%s pad=%d: local = %q", order.name, pad, res.TakenAtLocal)
			}
			// The offset tag is read from the raw IFDs, which needs the same
			// bytes: a truncated segment lost the hour as well as the date.
			if res.TZOffset != 7200 {
				t.Errorf("%s pad=%d: offset = %d, want 7200", order.name, pad, res.TZOffset)
			}
		}

		// And the window this replaced: the largest EXIF a JPEG can hold,
		// behind a JFIF APP0, ends 21 bytes past 64KiB. Handed that much of
		// the file, goexif has a segment whose own length header promises
		// more than it was given, and reads nothing at all.
		whole := jpegWithBigEXIF(order.o, "2026:09:21 16:23:36", "+02:00", 65430)
		if len(whole) <= jpegEXIFWindow {
			t.Fatalf("%s: sample is %d bytes, inside the old window", order.name, len(whole))
		}
		if _, err := Parse(bytes.NewReader(whole[:jpegEXIFWindow])); err == nil {
			t.Errorf("%s: a cut-short segment parsed, so this test proves nothing", order.name)
		}
	}
}

// The other way the window lost a date, and the commoner one: EXIF is not
// always the first segment. A writer that puts XMP, a Photoshop block or a
// Ducky segment ahead of it pushes the EXIF APP1 far into the file, and a
// window that ends mid-segment finds no EXIF at all rather than a short one.
func TestParseAnyReadsEXIFBehindAnotherAPP1(t *testing.T) {
	jpeg := jpegWithBigEXIF(binary.LittleEndian, "2026:09:21 16:23:36", "+02:00", 60000)
	// 20KB of XMP between APP0 and the EXIF segment, as Adobe's writers emit.
	xmp := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), bytes.Repeat([]byte{' '}, 20000)...)
	seg := make([]byte, 4+len(xmp))
	seg[0], seg[1] = 0xFF, 0xE1
	binary.BigEndian.PutUint16(seg[2:], uint16(2+len(xmp)))
	copy(seg[4:], xmp)
	// After SOI and the JFIF APP0, whose 18 bytes count its own marker.
	const afterAPP0 = 2 + 18
	withXMP := append(append(append([]byte{}, jpeg[:afterAPP0]...), seg...), jpeg[afterAPP0:]...)

	res, err := ParseAny(withXMP)
	if err != nil {
		t.Fatalf("%d bytes: %v", len(withXMP), err)
	}
	if res.TakenAtLocal != "2026-09-21T16:23:36" || res.TZOffset != 7200 {
		t.Errorf("local = %q, tz = %d", res.TakenAtLocal, res.TZOffset)
	}
	// The EXIF segment now begins past the old window, so nothing of it was
	// in reach: this is the file that was filed under its own mtime.
	if _, err := Parse(bytes.NewReader(withXMP[:jpegEXIFWindow])); err == nil {
		t.Error("the old window read this file, so this test proves nothing")
	}
}

// The segment is walked, not searched, so the six bytes that mark it cannot
// be matched inside the image data, and a frame this cannot walk still falls
// back to searching its front.
func TestJPEGEXIFSegmentWalksTheMarkers(t *testing.T) {
	jpeg := jpegWithBigEXIF(binary.LittleEndian, "2026:09:21 16:23:36", "+02:00", 100)
	seg, ok := jpegEXIFSegment(jpeg)
	if !ok {
		t.Fatal("no segment found")
	}
	// SOI, the segment itself, EOI, and nothing else.
	if !bytes.HasPrefix(seg, []byte{0xFF, 0xD8, 0xFF, 0xE1}) {
		t.Errorf("segment does not begin with SOI and APP1: % x", seg[:4])
	}
	if !bytes.HasSuffix(seg, []byte{0xFF, 0xD9}) {
		t.Error("segment does not end with EOI")
	}
	if bytes.Count(seg, []byte("Exif\x00\x00")) != 1 {
		t.Error("want exactly one EXIF header in the segment handed on")
	}

	for _, bad := range [][]byte{
		nil,
		[]byte("not a jpeg at all"),
		{0xFF, 0xD8},                         // SOI and nothing else
		{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, // a segment that lies about its length
		{0xFF, 0xD8, 0xFF, 0xDA, 0x00, 0x08, 1, 1, 0, 0}, // image data, no metadata
		append([]byte{0xFF, 0xD8, 0xFF, 0xDA, 0x00, 0x08, 1, 1, 0, 0}, "Exif\x00\x00II*\x00"...),
	} {
		if _, ok := jpegEXIFSegment(bad); ok {
			t.Errorf("want no segment from % x", bad)
		}
	}
}

// A file with no EXIF is ordinary — a PNG, a screenshot — and must still be
// an error rather than a panic or a date from nowhere.
func TestParseAnyOnAFrameWithNoEXIF(t *testing.T) {
	plain := []byte{0xFF, 0xD8, 0xFF, 0xDA, 0x00, 0x08, 1, 1, 0, 0, 0x7F, 0x7F, 0xFF, 0xD9}
	if _, err := ParseAny(plain); err == nil {
		t.Error("want an error for a JPEG with no EXIF")
	}
}
