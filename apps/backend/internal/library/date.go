package library

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/memries/memries/internal/db"
)

// SetDate writes a corrected capture time into a photo's file, stamps the
// file's mtime with it, and indexes the file again (ADR 0035). local is the
// wall clock the timeline shows, "2006-01-02T15:04" or with seconds. The
// photo's own UTC offset is kept: a correction moves the clock, not the zone.
func (s *Service) SetDate(ctx context.Context, key, local string) (*db.Photo, error) {
	wall, err := parseLocal(local)
	if err != nil {
		return nil, err
	}
	if s.Exiftool == "" {
		return nil, ErrNoExiftool
	}
	loc, err := s.locate(ctx, key)
	if err != nil {
		return nil, err
	}
	offset := loc.photo.TZOffset
	instant := wall.Add(-time.Duration(offset) * time.Second)
	args, err := dateArgs(filepath.Ext(loc.abs), wall, instant, offset)
	if err != nil {
		return nil, err
	}
	// -overwrite_original writes a new file beside the original and renames
	// it over, so a failure half-way leaves the original as it was.
	args = append([]string{"-q", "-m", "-overwrite_original"}, append(args, loc.abs)...)
	cmd := exec.CommandContext(ctx, s.Exiftool, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "permission") {
			return nil, fmt.Errorf("%w: %s", ErrNotWritable, msg)
		}
		return nil, fmt.Errorf("exiftool: %v: %s", err, msg)
	}
	// The mtime as well, for a format whose tag the indexer cannot read back
	// and for anything else that goes by file times.
	if err := os.Chtimes(loc.abs, instant, instant); err != nil {
		s.log().Warn("stamp mtime", "key", key, "err", err)
	}
	if s.Index != nil {
		if err := s.Index(loc.photo.Storage.Path); err != nil {
			return nil, fmt.Errorf("written, but indexing it again failed: %w", err)
		}
	}
	return s.Catalog.GetPhoto(ctx, "", key)
}

func parseLocal(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.Parse(layout, v); err == nil {
			if t.Year() < 1800 || t.After(time.Now().Add(48*time.Hour)) {
				return time.Time{}, ErrBadDate
			}
			return t, nil
		}
	}
	return time.Time{}, ErrBadDate
}

// dateArgs are the exiftool tags for one format. wall is the clock as the
// photo shows it; instant the same moment in UTC.
func dateArgs(ext string, wall, instant time.Time, offset int) ([]string, error) {
	const exifLayout = "2006:01:02 15:04:05"
	zone := offsetString(offset)
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".heic", ".heif", ".png", ".webp", ".tif", ".tiff":
		args := []string{
			"-EXIF:DateTimeOriginal=" + wall.Format(exifLayout),
			"-EXIF:CreateDate=" + wall.Format(exifLayout),
		}
		if offset != 0 {
			args = append(args, "-EXIF:OffsetTimeOriginal="+zone, "-EXIF:OffsetTime="+zone)
		}
		return args, nil
	case ".mp4", ".m4v", ".mov", ".3gp":
		// QuickTime dates are UTC by definition; the Apple key carries the
		// offset, and the indexer prefers it for that reason (ADR 0026).
		utc := instant.UTC().Format(exifLayout)
		return []string{
			"-QuickTime:CreateDate=" + utc,
			"-QuickTime:ModifyDate=" + utc,
			"-QuickTime:MediaCreateDate=" + utc,
			"-QuickTime:TrackCreateDate=" + utc,
			"-Keys:CreationDate=" + wall.Format(exifLayout) + zone,
		}, nil
	default:
		return nil, ErrNoDateTag
	}
}

func offsetString(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	return fmt.Sprintf("%s%02d:%02d", sign, seconds/3600, seconds%3600/60)
}
