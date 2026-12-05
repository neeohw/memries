// Package library holds what an admin does to files already in the library:
// delete them to the trash, restore or empty it, and correct a date in the
// file itself (ADR 0035).
//
// All of it writes originals, so all of it is local Folders only: a WebDAV
// Folder is read-only here, as it is everywhere.
package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/sources"
	"github.com/memries/memries/internal/storage"
)

// TrashDays is how long a deleted item can be restored.
const TrashDays = 60

var (
	// ErrNotWritable is a photo whose file this server cannot change: in a
	// WebDAV Folder, or on a disk its user may not write.
	ErrNotWritable = errors.New("this photo's file cannot be changed from here")
	// ErrOccupied is a restore whose original path holds another file now.
	ErrOccupied = errors.New("another file is where this one was")
	// ErrBadDate is a date that is not one.
	ErrBadDate = errors.New("not a date and time")
	// ErrNoDateTag is a format with no date tag both exiftool writes and the
	// indexer reads.
	ErrNoDateTag = errors.New("this format has no date that can be written")
	// ErrNoExiftool is a server without exiftool installed.
	ErrNoExiftool = errors.New("exiftool is not installed")
)

// Catalog is the part of the store this needs.
type Catalog interface {
	GetPhoto(ctx context.Context, viewer, key string) (*db.Photo, error)
	TrashPhoto(ctx context.Context, key, fromPath, trashPath string, at time.Time) error
	ListTrash(ctx context.Context) ([]db.Trashed, error)
	ExpiredTrash(ctx context.Context, cutoff time.Time) ([]db.Trashed, error)
	GetTrash(ctx context.Context, key string) (*db.Trashed, error)
	UntrashPhoto(ctx context.Context, key string) error
	PurgePhoto(ctx context.Context, key string) error
}

// Files finds a Source key on the local disk.
type Files interface {
	LocalPath(ctx context.Context, key string) (string, bool)
}

type Service struct {
	Catalog Catalog
	Files   Files
	// Index indexes one file again, through the queue uploads use.
	Index func(key string) error
	// ThumbRoot is where thumbnail paths in a row are relative to.
	ThumbRoot string
	// Exiftool is the program's path; empty means not installed.
	Exiftool string
	Log      *slog.Logger
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// located is a photo's file on disk.
type located struct {
	photo *db.Photo
	// abs is the file; root is its Folder's root; rest the path below it.
	abs, root, rest string
}

func (s *Service) locate(ctx context.Context, key string) (*located, error) {
	p, err := s.Catalog.GetPhoto(ctx, "", key)
	if err != nil {
		return nil, err
	}
	if p.DeletedAt != nil {
		return nil, db.ErrNotFound
	}
	// Each refusal says which check it failed: the log line is all an admin
	// has to go on, and "cannot be changed" alone does not say why.
	if p.Storage.Backend != sources.Backend {
		return nil, fmt.Errorf("%w: stored in %q, not a Folder", ErrNotWritable, p.Storage.Backend)
	}
	abs, ok := s.Files.LocalPath(ctx, p.Storage.Path)
	if !ok {
		return nil, fmt.Errorf("%w: %s is not a file on this server's disk (WebDAV, excluded, or missing)", ErrNotWritable, p.Storage.Path)
	}
	_, rest, found := strings.Cut(p.Storage.Path, "/")
	if !found || rest == "" {
		return nil, fmt.Errorf("%w: %s has no path below its Folder", ErrNotWritable, p.Storage.Path)
	}
	root := strings.TrimSuffix(abs, filepath.FromSlash(rest))
	if root == abs {
		return nil, fmt.Errorf("%w: %s does not end in %s", ErrNotWritable, abs, rest)
	}
	return &located{photo: p, abs: abs, root: filepath.Clean(root), rest: rest}, nil
}

// Refusal is one photo Delete left alone, and why.
type Refusal struct {
	Key    string `json:"id"`
	Reason string `json:"reason"`
}

// Delete moves each photo's file to its Folder's trash and takes it out of
// the library. One that cannot be moved is refused on its own; the rest go.
func (s *Service) Delete(ctx context.Context, keys []string) (int, []Refusal) {
	var refused []Refusal
	n := 0
	for _, key := range keys {
		if err := s.deleteOne(ctx, key); err != nil {
			s.log().Warn("delete photo", "key", key, "err", err)
			refused = append(refused, Refusal{Key: key, Reason: reason(err)})
			continue
		}
		n++
	}
	return n, refused
}

func (s *Service) deleteOne(ctx context.Context, key string) error {
	loc, err := s.locate(ctx, key)
	if err != nil {
		return err
	}
	dest := freePath(filepath.Join(loc.root, storage.TrashDir, filepath.FromSlash(loc.rest)))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	// A rename: the trash is in the Folder, on the same filesystem.
	if err := os.Rename(loc.abs, dest); err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	if err := s.Catalog.TrashPhoto(ctx, key, loc.photo.Storage.Path, dest, s.now()); err != nil {
		// The catalog would not take it: put the file back rather than leave
		// a photo the library shows and the disk has hidden.
		_ = os.Rename(dest, loc.abs)
		return err
	}
	return nil
}

// Trash is every deleted item.
func (s *Service) Trash(ctx context.Context) ([]db.Trashed, error) {
	return s.Catalog.ListTrash(ctx)
}

// Restore puts a deleted item's file back where it was and indexes it, which
// brings its row back with its favorites and Albums.
func (s *Service) Restore(ctx context.Context, key string) error {
	item, err := s.Catalog.GetTrash(ctx, key)
	if err != nil {
		return err
	}
	dest, ok := s.Files.LocalPath(ctx, item.FromPath)
	if !ok {
		return ErrNotWritable
	}
	if _, err := os.Lstat(dest); err == nil {
		return ErrOccupied
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	if err := os.Rename(item.TrashPath, dest); err != nil {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	if err := s.Catalog.UntrashPhoto(ctx, key); err != nil {
		return err
	}
	if s.Index != nil {
		// Back on disk whatever this says: the next scan reads it if this
		// could not.
		if err := s.Index(item.FromPath); err != nil {
			s.log().Warn("index restored photo", "key", key, "err", err)
		}
	}
	return nil
}

// Purge removes a deleted item for good: the file, its thumbnails, its row.
func (s *Service) Purge(ctx context.Context, key string) error {
	item, err := s.Catalog.GetTrash(ctx, key)
	if err != nil {
		return err
	}
	return s.purge(ctx, *item)
}

func (s *Service) purge(ctx context.Context, item db.Trashed) error {
	if err := os.Remove(item.TrashPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrNotWritable, err)
	}
	if s.ThumbRoot != "" {
		t := item.Photo.Thumbs
		for _, rel := range []string{t.S256, t.S512, t.S1024, t.S2048} {
			if rel != "" {
				_ = os.Remove(filepath.Join(s.ThumbRoot, rel))
			}
		}
	}
	return s.Catalog.PurgePhoto(ctx, item.Photo.Key)
}

// EmptyExpired purges what was deleted more than TrashDays ago.
func (s *Service) EmptyExpired(ctx context.Context) {
	items, err := s.Catalog.ExpiredTrash(ctx, s.now().AddDate(0, 0, -TrashDays))
	if err != nil {
		s.log().Warn("read expired trash", "err", err)
		return
	}
	for _, item := range items {
		if err := s.purge(ctx, item); err != nil {
			s.log().Warn("empty trash", "key", item.Photo.Key, "err", err)
			continue
		}
		s.log().Info("emptied from trash", "key", item.Photo.Key, "path", item.FromPath)
	}
}

// RunJanitor empties expired trash when it starts and once an hour after,
// until ctx ends.
func (s *Service) RunJanitor(ctx context.Context) {
	s.EmptyExpired(ctx)
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.EmptyExpired(ctx)
		}
	}
}

// freePath is p, or p with -2, -3… before the extension when p is taken: a
// photo deleted twice from the same path keeps both copies in the trash.
func freePath(p string) string {
	if _, err := os.Lstat(p); err != nil {
		return p
	}
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for n := 2; ; n++ {
		c := fmt.Sprintf("%s-%d%s", stem, n, ext)
		if _, err := os.Lstat(c); err != nil {
			return c
		}
	}
}

func reason(err error) string {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return "not found"
	case errors.Is(err, ErrNotWritable):
		return "not writable"
	default:
		return "failed"
	}
}
