package api

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode"
)

/*
A download is a ZIP of the Album's Originals, assembled as it is sent.

Nothing is buffered: the Pi this runs on has 1.9GB of RAM and no swap, and an
Album can be larger than the machine. One file is in flight at a time, so the
ceiling is a copy buffer rather than the Album's size.

The entries are stored, not deflated. JPEGs, HEICs and MP4s are already
compressed, so deflate would spend four Cortex-A53 cores to save about nothing
— and on a box whose Originals arrive over wifi from a NAS, the archive should
cost no more CPU than the copy itself.
*/

/** zipEntryNames picks a safe, unique name inside the archive for each path. */
func zipEntryNames(paths []string) []string {
	out := make([]string, len(paths))
	// Keyed on the folded name: a ZIP may legally hold Photo.JPG beside
	// photo.jpg, and Windows and macOS would then refuse to extract one of
	// them, or quietly overwrite.
	seen := make(map[string]int, len(paths))
	for i, p := range paths {
		name := safeEntryName(p)
		key := strings.ToLower(name)
		if n, clash := seen[key]; clash {
			n++
			seen[key] = n
			ext := path.Ext(name)
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext)
		} else {
			seen[key] = 1
		}
		out[i] = name
	}
	return out
}

// safeEntryName reduces a storage path to a bare filename an extractor on any
// of the three desktop platforms will accept.
func safeEntryName(p string) string {
	// Both separators, because the path came from a Source that may be a
	// WebDAV server or a Windows share, not necessarily this filesystem.
	name := p
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r == 0x7f:
			return -1
		// Reserved on Windows, and ":" also confuses the Finder.
		case strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		default:
			return r
		}
	}, name)
	// A leading dot hides the file; trailing dots and spaces are dropped by
	// Windows, which turns two names into one.
	name = strings.TrimRight(name, ". ")
	name = strings.TrimLeft(name, ".")
	if strings.TrimSpace(name) == "" {
		return "photo"
	}
	return name
}

/*
contentDisposition names the file the browser saves.

Two spellings of the same name, which is what RFC 6266 asks for: a plain
`filename` that is ASCII for anything old, and a `filename*` carrying the real
one. An Album called "Zürich ☀️" is common and its name should survive.
*/
func contentDisposition(albumName string) string {
	full := strings.TrimSpace(albumName)
	if full == "" {
		full = "album"
	}
	ascii := asciiFallback(full)
	return fmt.Sprintf(
		"attachment; filename=%q; filename*=UTF-8''%s",
		ascii+".zip",
		url.PathEscape(full+".zip"),
	)
}

func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r > unicode.MaxASCII, r < 0x20, r == 0x7f:
			b.WriteByte('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('_')
		case r == '"':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(b.String(), ". ")
	if strings.TrimSpace(out) == "" {
		return "album"
	}
	return out
}
