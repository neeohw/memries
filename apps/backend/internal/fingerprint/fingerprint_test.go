package fingerprint

import (
	"bytes"
	"encoding/binary"
	"image"
	imgjpeg "image/jpeg"
	"io"
	"testing"
)

func encoded(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range img.Pix {
		img.Pix[i] = shade + uint8(i%7)
	}
	var b bytes.Buffer
	if err := imgjpeg.Encode(&b, img, &imgjpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withApp1 puts an APP1 segment holding payload right after SOI, where a
// camera writes its EXIF.
func withApp1(jpg, payload []byte) []byte {
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpg[2:]...)
}

func of(t *testing.T, data []byte, name string) string {
	t.Helper()
	fp, err := Of(bytes.NewReader(data), name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return fp
}

// The case this package exists for: Android zeroes the location in place,
// so the file keeps its length and its pixels and changes its hash.
func TestJPEGWithItsLocationZeroedIsTheSamePhoto(t *testing.T) {
	base := encoded(t, 40)
	original := withApp1(base, []byte("Exif\x00\x00GPS 51.0543 3.7174"))
	redacted := withApp1(base, []byte("Exif\x00\x00GPS \x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	if len(original) != len(redacted) || bytes.Equal(original, redacted) {
		t.Fatal("fixture: want same length, different bytes")
	}
	a, b := of(t, original, "PXL_1.jpg"), of(t, redacted, "32945.jpg")
	if a == "" || a != b {
		t.Fatalf("fingerprints %q and %q, want equal and set", a, b)
	}
	if bare := of(t, base, "x.jpeg"); bare != a {
		t.Fatalf("no metadata at all: %q, want %q", bare, a)
	}
}

func TestDifferentPixelsAreDifferentPhotos(t *testing.T) {
	if of(t, encoded(t, 40), "a.jpg") == of(t, encoded(t, 41), "b.jpg") {
		t.Fatal("two different images share a fingerprint")
	}
}

func box(kind string, payload []byte) []byte {
	b := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
	copy(b[4:], kind)
	return append(b, payload...)
}

func TestClipWithItsLocationZeroedIsTheSameClip(t *testing.T) {
	ftyp := box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2mp41"))
	media := box("mdat", bytes.Repeat([]byte{1, 2, 3, 4, 5}, 100))
	original := append(append(append([]byte{}, ftyp...), box("moov", []byte("udta\xa9xyz+51.0543+003.7174/"))...), media...)
	redacted := append(append(append([]byte{}, ftyp...), box("moov", []byte("udta\xa9xyz\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))...), media...)
	a, b := of(t, original, "PXL_1.mp4"), of(t, redacted, "123.MOV")
	if a == "" || a != b {
		t.Fatalf("fingerprints %q and %q, want equal and set", a, b)
	}
	other := append(append([]byte{}, ftyp...), box("mdat", bytes.Repeat([]byte{9}, 500))...)
	if of(t, other, "c.m4v") == a {
		t.Fatal("different media data share a fingerprint")
	}
}

// A 64-bit box size and a final box that runs to the end of the file are
// both how real recorders write a long clip.
func TestClipBoxSizesLargeAndToTheEnd(t *testing.T) {
	payload := bytes.Repeat([]byte{7}, 64)
	large := make([]byte, 16)
	binary.BigEndian.PutUint32(large, 1)
	copy(large[4:], "mdat")
	binary.BigEndian.PutUint64(large[8:], uint64(16+len(payload)))
	toEnd := []byte{0, 0, 0, 0, 'm', 'd', 'a', 't'}
	a := of(t, append(large, payload...), "a.mp4")
	b := of(t, append(toEnd, payload...), "b.mp4")
	if a == "" || a != b {
		t.Fatalf("fingerprints %q and %q, want equal and set", a, b)
	}
}

func TestOtherFormatsHaveNone(t *testing.T) {
	r := &countingReader{r: bytes.NewReader([]byte("\x89PNG whatever"))}
	fp, err := Of(r, "a.png")
	if err != nil || fp != "" {
		t.Fatalf("png: %q, %v", fp, err)
	}
	if r.n != 13 {
		t.Fatalf("read %d bytes, want the whole file", r.n)
	}
	if Supports("a.heic") || !Supports("A.JPG") || !Supports("b.mov") {
		t.Fatal("Supports")
	}
}

// Of must drain its reader even when the file is not what its name says, so
// a TeeReader behind it still hashes the whole file.
func TestMalformedDrainsTheReader(t *testing.T) {
	r := &countingReader{r: bytes.NewReader([]byte("not a jpeg at all, really"))}
	if _, err := Of(r, "a.jpg"); err == nil {
		t.Fatal("want an error")
	}
	if r.n != 25 {
		t.Fatalf("read %d bytes, want 25", r.n)
	}
	if _, err := Of(bytes.NewReader(box("moov", nil)), "a.mp4"); err == nil {
		t.Fatal("clip with no mdat: want an error")
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}
