package exif

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// jpegWithBrokenGPS builds a JPEG whose IFD0 points at a GPS sub-IFD with an
// entry of zero length — what a Fairphone 4 writes, and what goexif refuses
// with "loading GPS sub-IFD: ... zero length tag value". The capture time and
// the orientation sit in the EXIF sub-IFD, which parses perfectly.
//
// orientation is written as given, so a value EXIF does not define can be
// exercised too: the same files write 0.
func jpegWithBrokenGPS(datetime, offset string, orientation uint16) []byte {
	o := binary.BigEndian // these files are big-endian, as it happens
	put16 := func(b []byte, v uint16) { o.PutUint16(b, v) }
	put32 := func(b []byte, v uint32) { o.PutUint32(b, v) }

	head := make([]byte, 8)
	copy(head, "MM\x00\x2a")
	put32(head[4:], 8)

	// IFD0: orientation, the EXIF pointer, the GPS pointer.
	ifd0 := make([]byte, 2+12*3+4)
	put16(ifd0, 3)
	put16(ifd0[2:], 0x0112) // Orientation, SHORT, inline
	put16(ifd0[4:], 3)
	put32(ifd0[6:], 1)
	put16(ifd0[10:], orientation)
	exifOff := uint32(8 + len(ifd0))
	put16(ifd0[14:], tagExifIFD)
	put16(ifd0[16:], 4)
	put32(ifd0[18:], 1)
	put32(ifd0[22:], exifOff)

	taken := append([]byte(datetime), 0)
	tz := append([]byte(offset), 0)
	sub := make([]byte, 2+12*2+4)
	put16(sub, 2)
	dataOff := exifOff + uint32(len(sub))
	put16(sub[2:], 0x9003) // DateTimeOriginal
	put16(sub[4:], typeASCII)
	put32(sub[6:], uint32(len(taken)))
	put32(sub[10:], dataOff)
	put16(sub[14:], tagOffsetTimeOriginal)
	put16(sub[16:], typeASCII)
	put32(sub[18:], uint32(len(tz)))
	put32(sub[22:], dataOff+uint32(len(taken)))

	gpsOff := dataOff + uint32(len(taken)+len(tz))
	put16(ifd0[26:], tagGPSIFD)
	put16(ifd0[28:], 4)
	put32(ifd0[30:], 1)
	put32(ifd0[34:], gpsOff)

	// The GPS sub-IFD: one entry, count 0. That is the malformation.
	gps := make([]byte, 2+12+4)
	put16(gps, 1)
	put16(gps[2:], 0x0001) // GPSLatitudeRef
	put16(gps[4:], typeASCII)
	put32(gps[6:], 0)

	tiff := append(head, ifd0...)
	tiff = append(tiff, sub...)
	tiff = append(tiff, taken...)
	tiff = append(tiff, tz...)
	tiff = append(tiff, gps...)

	body := append(append([]byte{}, "Exif\x00\x00"...), tiff...)
	app1 := make([]byte, 4+len(body))
	app1[0], app1[1] = 0xFF, 0xE1
	binary.BigEndian.PutUint16(app1[2:], uint16(2+len(body)))
	copy(app1[4:], body)

	out := append([]byte{0xFF, 0xD8}, app1...)
	out = append(out, 0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00)
	return append(out, 0xFF, 0xD9)
}

// The bug two photos found: goexif reports a malformed sub-IFD as an error
// but still hands back everything it read before it — and this discarded all
// of it, so a photo with a perfectly good DateTimeOriginal was filed under
// its file timestamp, weeks from where it belonged.
func TestParseKeepsTheCaptureTimeWhenASubIFDIsBroken(t *testing.T) {
	res, err := ParseAny(jpegWithBrokenGPS("2026:08:14 14:42:00", "+02:00", 1))
	if err != nil {
		t.Fatalf("err = %v, want the photo read anyway", err)
	}
	if res.TakenAtLocal != "2026-08-14T14:42:00" {
		t.Errorf("local = %q", res.TakenAtLocal)
	}
	if res.TZOffset != 7200 {
		t.Errorf("offset = %d, want 7200", res.TZOffset)
	}
	// What is lost is the broken sub-IFD itself, and nothing else.
	if res.EXIF.GPS != nil {
		t.Errorf("GPS = %+v, want none", res.EXIF.GPS)
	}
}

// An orientation outside EXIF's 1..8 is no orientation. The same files write
// 0, which stored literally would be an orientation nothing can act on.
func TestParseRejectsAnOrientationOutsideTheDefinedRange(t *testing.T) {
	for _, o := range []uint16{0, 9, 65535} {
		res, err := ParseAny(jpegWithBrokenGPS("2026:08:14 14:42:00", "+02:00", o))
		if err != nil {
			t.Fatalf("orientation %d: %v", o, err)
		}
		if res.Orientation != 1 {
			t.Errorf("orientation %d stored as %d, want 1", o, res.Orientation)
		}
	}
	res, err := ParseAny(jpegWithBrokenGPS("2026:08:14 14:42:00", "+02:00", 6))
	if err != nil {
		t.Fatal(err)
	}
	if res.Orientation != 6 {
		t.Errorf("orientation 6 stored as %d", res.Orientation)
	}
}

// A file that is broken where it matters is still an error: a corrupt EXIF
// sub-IFD, or no TIFF block at all, must not read as a photo with no date.
func TestParseStillFailsOnACriticalError(t *testing.T) {
	if _, err := Parse(bytes.NewReader([]byte("not a jpeg, not a tiff"))); err == nil {
		t.Error("want an error")
	}
}
