package index

import (
	"testing"
	"time"

	"github.com/memries/memries/internal/exif"
	"github.com/memries/memries/internal/storage"
)

func TestResolveCaptureTimePrefersExifOverFileTimes(t *testing.T) {
	exifTaken := time.Date(2024, 8, 25, 16, 30, 1, 0, time.UTC)
	got := ResolveCaptureTime(exif.Result{
		TakenAt:      exifTaken,
		TakenAtLocal: "2024-08-25T18:30:01",
		TZOffset:     2 * 3600,
	}, storage.ObjectInfo{
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		ModTime:   time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if got.Source != SourceEXIF {
		t.Fatalf("source %q, want %q", got.Source, SourceEXIF)
	}
	if got.TakenAtLocal != "2024-08-25T18:30:01" {
		t.Fatalf("local %q", got.TakenAtLocal)
	}
	if got.TZOffset != 2*3600 {
		t.Fatalf("offset %d", got.TZOffset)
	}
	if got.TakenAt.UTC().Format(time.RFC3339) != "2024-08-25T16:30:01Z" {
		t.Fatalf("utc %s", got.TakenAt.UTC())
	}
}

func TestResolveCaptureTimeUsesBirthWhenExifMissing(t *testing.T) {
	birth := time.Date(2023, 3, 15, 9, 0, 0, 0, time.UTC)
	got := ResolveCaptureTime(exif.Result{}, storage.ObjectInfo{
		CreatedAt: birth,
		ModTime:   time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if got.Source != SourceBirth {
		t.Fatalf("source %q, want %q", got.Source, SourceBirth)
	}
	if got.TakenAtLocal != "2023-03-15T09:00:00" {
		t.Fatalf("local %q", got.TakenAtLocal)
	}
	if !got.TakenAt.Equal(birth) {
		t.Fatalf("utc %s", got.TakenAt)
	}
}

func TestResolveCaptureTimeIgnoresTheBirthOfACopy(t *testing.T) {
	mtime := time.Date(2019, 7, 2, 18, 0, 0, 0, time.UTC)
	got := ResolveCaptureTime(exif.Result{}, storage.ObjectInfo{
		CreatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		ModTime:   mtime,
	})
	if got.Source != SourceMtime || !got.TakenAt.Equal(mtime) {
		t.Fatalf("a copy born after its mtime: got %s from %q, want the mtime", got.TakenAt, got.Source)
	}
}

func TestResolveCaptureTimeUsesModTimeWhenBirthAndExifMissing(t *testing.T) {
	mtime := time.Date(2022, 6, 1, 12, 0, 0, 0, time.UTC)
	got := ResolveCaptureTime(exif.Result{}, storage.ObjectInfo{ModTime: mtime})
	if got.Source != SourceMtime {
		t.Fatalf("source %q, want %q", got.Source, SourceMtime)
	}
	if got.TakenAtLocal != "2022-06-01T12:00:00" {
		t.Fatalf("local %q", got.TakenAtLocal)
	}
}

// WhatsApp strips EXIF and names the file after the day (ADR 0035).
func TestResolveCaptureTimeReadsWhatsAppNames(t *testing.T) {
	saved := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		key, local string
		mtime      time.Time
	}{
		{"src/phone/IMG-20240504-WA0001.jpg", "2024-05-04T12:00:00", saved},
		{"src/VID-20240504-WA0003.mp4", "2024-05-04T18:22:05", time.Date(2024, 5, 4, 18, 22, 5, 0, time.UTC)},
		{"src/WhatsApp Image 2024-05-04 at 21.07.33.jpeg", "2024-05-04T21:07:33", saved},
		{"src/WhatsApp Video 2023-12-31 at 23.59.59 (2).mp4", "2023-12-31T23:59:59", saved},
	}
	for _, c := range cases {
		got := ResolveCaptureTime(exif.Result{}, storage.ObjectInfo{Key: c.key, ModTime: c.mtime})
		if got.Source != SourceFilename || got.TakenAtLocal != c.local {
			t.Errorf("%s: got %s %q, want filename %q", c.key, got.Source, got.TakenAtLocal, c.local)
		}
	}
	// EXIF still wins, and names that are not dates fall through to file times.
	got := ResolveCaptureTime(exif.Result{TakenAtLocal: "2024-05-01T10:00:00"},
		storage.ObjectInfo{Key: "IMG-20240504-WA0001.jpg", ModTime: saved})
	if got.Source != SourceEXIF {
		t.Errorf("EXIF lost to the name: %s", got.Source)
	}
	for _, key := range []string{"IMG-20240231-WA0001.jpg", "IMG_20240504_123456.jpg", "IMG-99991231-WA1.jpg"} {
		if got := ResolveCaptureTime(exif.Result{}, storage.ObjectInfo{Key: key, ModTime: saved}); got.Source != SourceMtime {
			t.Errorf("%s: source %s, want mtime", key, got.Source)
		}
	}
}
