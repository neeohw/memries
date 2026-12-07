// Package fingerprint hashes what a file shows rather than what it holds
// (ADR 0036).
//
// Android hands an app without ACCESS_MEDIA_LOCATION a copy of a photo or a
// clip whose location bytes are overwritten with zeros, at the same offsets
// and the same length. A browser upload from a phone is such a copy. Its
// SHA-256 differs from the original's, so the content hash that is a photo's
// identity sees two photos where there is one.
//
// The fingerprint leaves out exactly the parts such an edit touches:
//
//   - JPEG: every APPn segment (EXIF, GPS and XMP live in APP1) and every
//     comment. The quantisation and Huffman tables, the frame header and the
//     entropy-coded scan are hashed, so two files with one fingerprint decode
//     to the same pixels.
//   - MP4, MOV, M4V: the payload of every top-level mdat box, which is the
//     encoded picture and sound. The location sits in moov/udta.
//
// Anything else has no fingerprint: HEIC keeps its EXIF inside mdat, so the
// MP4 rule would not leave it out, and PNG or WebP from a phone carry no
// location to redact.
package fingerprint

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

type format int

const (
	none format = iota
	jpeg
	bmff
)

func formatOf(name string) format {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return jpeg
	case ".mp4", ".m4v", ".mov":
		return bmff
	}
	return none
}

// Supports reports whether a file of this name gets a fingerprint.
func Supports(name string) bool { return formatOf(name) != none }

// ErrMalformed is a file whose structure is not what its name says.
var ErrMalformed = errors.New("fingerprint: malformed file")

// Of reads r to its end and returns the fingerprint, "" for a format it does
// not read. It always consumes the whole reader, so it can sit behind an
// io.TeeReader that hashes the file as well.
func Of(r io.Reader, name string) (string, error) {
	h := sha256.New()
	var err error
	switch formatOf(name) {
	case jpeg:
		err = jpegContent(bufio.NewReader(r), h)
	case bmff:
		err = bmffContent(r, h)
	default:
		_, err = io.Copy(io.Discard, r)
		return "", err
	}
	if err != nil {
		_, _ = io.Copy(io.Discard, r)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// jpegContent hashes the segments that decide the pixels, then everything
// from the start of the scan to the end of the file.
func jpegContent(r *bufio.Reader, h io.Writer) error {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return fmt.Errorf("%w: no JPEG start", ErrMalformed)
	}
	for {
		b, err := r.ReadByte()
		if err != nil {
			return fmt.Errorf("%w: ended before the scan", ErrMalformed)
		}
		if b != 0xFF {
			return fmt.Errorf("%w: expected a marker", ErrMalformed)
		}
		marker := byte(0xFF)
		for marker == 0xFF { // fill bytes
			if marker, err = r.ReadByte(); err != nil {
				return fmt.Errorf("%w: ended inside a marker", ErrMalformed)
			}
		}
		switch {
		case marker == 0xD9: // EOI before any scan
			return nil
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // no length
			h.Write([]byte{0xFF, marker})
			continue
		}
		var l [2]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return fmt.Errorf("%w: ended inside a segment", ErrMalformed)
		}
		n := int64(binary.BigEndian.Uint16(l[:]))
		if n < 2 {
			return fmt.Errorf("%w: segment length %d", ErrMalformed, n)
		}
		metadata := (marker >= 0xE0 && marker <= 0xEF) || marker == 0xFE
		if metadata {
			if _, err := io.CopyN(io.Discard, r, n-2); err != nil {
				return fmt.Errorf("%w: ended inside a segment", ErrMalformed)
			}
			continue
		}
		h.Write([]byte{0xFF, marker})
		h.Write(l[:])
		if _, err := io.CopyN(h, r, n-2); err != nil {
			return fmt.Errorf("%w: ended inside a segment", ErrMalformed)
		}
		if marker == 0xDA { // start of scan: the rest is image data
			_, err := io.Copy(h, r)
			return err
		}
	}
}

// bmffContent hashes the payload of every top-level mdat box and skips the
// rest. A file with no mdat has nothing to recognise it by.
func bmffContent(r io.Reader, h io.Writer) error {
	found := false
	for {
		var hdr [8]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("%w: ended inside a box header", ErrMalformed)
		}
		size := int64(binary.BigEndian.Uint32(hdr[0:4]))
		kind := string(hdr[4:8])
		head := int64(8)
		toEnd := false
		switch size {
		case 0:
			toEnd = true
		case 1:
			var big [8]byte
			if _, err := io.ReadFull(r, big[:]); err != nil {
				return fmt.Errorf("%w: ended inside a box header", ErrMalformed)
			}
			size = int64(binary.BigEndian.Uint64(big[:]))
			head = 16
		}
		if !toEnd && size < head {
			return fmt.Errorf("%w: box %q of %d bytes", ErrMalformed, kind, size)
		}
		var dst io.Writer = io.Discard
		if kind == "mdat" {
			dst, found = h, true
		}
		if toEnd {
			if _, err := io.Copy(dst, r); err != nil {
				return err
			}
			break
		}
		if _, err := io.CopyN(dst, r, size-head); err != nil {
			return fmt.Errorf("%w: box %q ended early", ErrMalformed, kind)
		}
	}
	if !found {
		return fmt.Errorf("%w: no mdat box", ErrMalformed)
	}
	return nil
}
