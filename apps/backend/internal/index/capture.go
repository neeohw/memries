package index

import (
	"path"
	"regexp"
	"strconv"
	"time"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/exif"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/video"
)

const (
	SourceEXIF = "exif"
	// SourceContainer is a video's own creation tags, which are not EXIF but
	// are just as authoritative about when it was shot (ADR 0029).
	SourceContainer = "container"
	// SourceFilename is the date WhatsApp writes into the names of the files
	// it saves, which carry no EXIF (ADR 0035).
	SourceFilename = "filename"
	SourceBirth    = "birth"
	SourceMtime    = "mtime"
)

type Capture struct {
	TakenAt      time.Time
	TakenAtLocal string
	TZOffset     int
	Source       string
}

func ResolveCaptureTime(ex exif.Result, info storage.ObjectInfo) Capture {
	if ex.TakenAtLocal != "" || !ex.TakenAt.IsZero() {
		local := ex.TakenAtLocal
		if local == "" {
			local = ex.TakenAt.UTC().Format("2006-01-02T15:04:05")
		}
		taken := ex.TakenAt
		if taken.IsZero() {
			taken = exif.UTCFromLocal(local, ex.TZOffset)
		}
		return Capture{
			TakenAt:      taken.UTC(),
			TakenAtLocal: local,
			TZOffset:     ex.TZOffset,
			Source:       SourceEXIF,
		}
	}
	if c, ok := captureFromName(info.Key, info.ModTime); ok {
		return c
	}
	// A birth time later than the modification time belongs to a copy: the
	// copy was born when it was made, and kept the original's mtime. That is
	// every uploaded file (ADR 0033) and every photo copied with its times
	// preserved, and for all of them the mtime is the one that says when.
	if !info.CreatedAt.IsZero() && (info.ModTime.IsZero() || !info.CreatedAt.After(info.ModTime)) {
		return captureFromFileTime(info.CreatedAt, SourceBirth)
	}
	if !info.ModTime.IsZero() {
		return captureFromFileTime(info.ModTime, SourceMtime)
	}
	return captureFromFileTime(time.Now().UTC(), SourceMtime)
}

// ResolveVideoCaptureTime is ResolveCaptureTime for a clip. The container's
// creation tags stand in for EXIF — including the UTC offset, which is why
// Apple's creationdate is preferred over creation_time (ADR 0026, ADR 0029) —
// and the fall back to file times is the same one stills get.
func ResolveVideoCaptureTime(v video.Info, info storage.ObjectInfo) Capture {
	c := ResolveCaptureTime(exif.Result{
		TakenAt:      v.TakenAt,
		TakenAtLocal: v.TakenAtLocal,
		TZOffset:     v.TZOffset,
	}, info)
	if c.Source == SourceEXIF {
		c.Source = SourceContainer
	}
	return c
}

func captureFromFileTime(t time.Time, source string) Capture {
	utc := t.UTC()
	return Capture{
		TakenAt:      utc,
		TakenAtLocal: utc.Format("2006-01-02T15:04:05"),
		TZOffset:     0,
		Source:       source,
	}
}

func CaptureChanged(existing db.Photo, next Capture) bool {
	if existing.TakenAtLocal != next.TakenAtLocal {
		return true
	}
	if existing.TZOffset != next.TZOffset {
		return true
	}
	if existing.TakenAtSource != "" && existing.TakenAtSource != next.Source {
		return true
	}
	return !existing.TakenAt.Equal(next.TakenAt)
}

func applyCapture(p *db.Photo, cap Capture) {
	p.TakenAt = cap.TakenAt
	p.TakenAtLocal = cap.TakenAtLocal
	p.TZOffset = cap.TZOffset
	p.TakenAtSource = cap.Source
}

var (
	// IMG-20240504-WA0001.jpg, VID-20240504-WA0003.mp4: the day only.
	whatsAppDay = regexp.MustCompile(`^(?:IMG|VID|PTT|AUD)-(\d{4})(\d{2})(\d{2})-WA\d+`)
	// WhatsApp Image 2024-05-04 at 12.34.56.jpeg: the day and the time.
	whatsAppStamp = regexp.MustCompile(`^WhatsApp (?:Image|Video) (\d{4})-(\d{2})-(\d{2}) at (\d{1,2})\.(\d{2})\.(\d{2})`)
)

// captureFromName reads the date WhatsApp puts in the names of what it saves
// (ADR 0035). A name with the day and no time takes the time of day from the
// mtime when that is the same day, and noon otherwise: noon keeps the photo
// on its day whatever zone the reader is in.
func captureFromName(key string, mtime time.Time) (Capture, bool) {
	name := path.Base(key)
	var y, mo, d, h, mi, sec int
	if m := whatsAppStamp.FindStringSubmatch(name); m != nil {
		y, mo, d = atoi(m[1]), atoi(m[2]), atoi(m[3])
		h, mi, sec = atoi(m[4]), atoi(m[5]), atoi(m[6])
	} else if m := whatsAppDay.FindStringSubmatch(name); m != nil {
		y, mo, d = atoi(m[1]), atoi(m[2]), atoi(m[3])
		h = 12
		if u := mtime.UTC(); !mtime.IsZero() && u.Year() == y && int(u.Month()) == mo && u.Day() == d {
			h, mi, sec = u.Hour(), u.Minute(), u.Second()
		}
	} else {
		return Capture{}, false
	}
	t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.UTC)
	// time.Date normalises 2024-02-31 into March; a name that is not a real
	// day is not a date.
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d || h > 23 || mi > 59 || sec > 59 ||
		y < 2009 || t.After(time.Now().Add(48*time.Hour)) {
		return Capture{}, false
	}
	return captureFromFileTime(t, SourceFilename), true
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
