package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/sources"
)

// memCatalog keeps photos and trash in maps, as the store does in tables.
type memCatalog struct {
	photos map[string]*db.Photo
	trash  map[string]db.Trashed
}

func (c *memCatalog) GetPhoto(_ context.Context, _, key string) (*db.Photo, error) {
	p, ok := c.photos[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (c *memCatalog) TrashPhoto(_ context.Context, key, from, to string, at time.Time) error {
	c.trash[key] = db.Trashed{Photo: *c.photos[key], FromPath: from, TrashPath: to, TrashedAt: at}
	c.photos[key].DeletedAt = &at
	return nil
}

func (c *memCatalog) ListTrash(context.Context) ([]db.Trashed, error) {
	var out []db.Trashed
	for _, t := range c.trash {
		out = append(out, t)
	}
	return out, nil
}

func (c *memCatalog) ExpiredTrash(_ context.Context, cutoff time.Time) ([]db.Trashed, error) {
	var out []db.Trashed
	for _, t := range c.trash {
		if t.TrashedAt.Before(cutoff) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (c *memCatalog) GetTrash(_ context.Context, key string) (*db.Trashed, error) {
	t, ok := c.trash[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return &t, nil
}

func (c *memCatalog) UntrashPhoto(_ context.Context, key string) error {
	delete(c.trash, key)
	return nil
}

func (c *memCatalog) PurgePhoto(_ context.Context, key string) error {
	delete(c.trash, key)
	delete(c.photos, key)
	return nil
}

// folders maps "<source id>/<rest>" under one root, like a local Folder.
type folders map[string]string

func (f folders) LocalPath(_ context.Context, key string) (string, bool) {
	id, rest, _ := strings.Cut(key, "/")
	root, ok := f[id]
	if !ok {
		return "", false
	}
	return filepath.Join(root, filepath.FromSlash(rest)), true
}

func setup(t *testing.T) (*Service, *memCatalog, string, *[]string) {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "2024/a.jpg"), "photo a")
	cat := &memCatalog{
		photos: map[string]*db.Photo{
			"p1": {Key: "p1", Storage: db.StoragePtr{Backend: sources.Backend, Path: "src/2024/a.jpg"},
				Thumbs: db.Thumbs{S256: "p1/256.jpg"}},
			"dav": {Key: "dav", Storage: db.StoragePtr{Backend: sources.Backend, Path: "nas/b.jpg"}},
		},
		trash: map[string]db.Trashed{},
	}
	var indexed []string
	thumbs := t.TempDir()
	write(t, filepath.Join(thumbs, "p1/256.jpg"), "thumb")
	s := &Service{
		Catalog:   cat,
		Files:     folders{"src": root},
		ThumbRoot: thumbs,
		Index: func(key string) error {
			indexed = append(indexed, key)
			cat.photos["p1"].DeletedAt = nil
			return nil
		},
	}
	return s, cat, root, &indexed
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestDeleteMovesToTheFoldersTrashAndRestoreBringsItBack(t *testing.T) {
	s, cat, root, indexed := setup(t)
	ctx := context.Background()

	n, refused := s.Delete(ctx, []string{"p1", "dav", "missing"})
	if n != 1 || len(refused) != 2 {
		t.Fatalf("deleted %d, refused %v", n, refused)
	}
	if refused[0].Reason != "not writable" || refused[1].Reason != "not found" {
		t.Errorf("reasons = %v", refused)
	}
	trashed := filepath.Join(root, ".memries-trash/2024/a.jpg")
	if exists(filepath.Join(root, "2024/a.jpg")) || !exists(trashed) {
		t.Fatal("file not moved to the trash")
	}
	if cat.photos["p1"].DeletedAt == nil {
		t.Error("photo still in the library")
	}

	// Deleting it again from the same place keeps both in the trash.
	if err := s.Restore(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(root, "2024/a.jpg")) || exists(trashed) {
		t.Fatal("file not restored")
	}
	if len(*indexed) != 1 || (*indexed)[0] != "src/2024/a.jpg" {
		t.Errorf("indexed %v", *indexed)
	}
	if len(cat.trash) != 0 {
		t.Error("restored item still listed")
	}
}

func TestRestoreRefusesToOverwrite(t *testing.T) {
	s, _, root, _ := setup(t)
	ctx := context.Background()
	if n, _ := s.Delete(ctx, []string{"p1"}); n != 1 {
		t.Fatal("not deleted")
	}
	write(t, filepath.Join(root, "2024/a.jpg"), "a different file")
	if err := s.Restore(ctx, "p1"); !errors.Is(err, ErrOccupied) {
		t.Fatalf("err = %v, want ErrOccupied", err)
	}
	if !exists(filepath.Join(root, ".memries-trash/2024/a.jpg")) {
		t.Error("trashed file lost")
	}
}

func TestTheTrashEmptiesAfterSixtyDays(t *testing.T) {
	s, cat, root, _ := setup(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	if n, _ := s.Delete(ctx, []string{"p1"}); n != 1 {
		t.Fatal("not deleted")
	}
	now = now.AddDate(0, 0, TrashDays-1)
	s.EmptyExpired(ctx)
	if len(cat.trash) != 1 {
		t.Fatal("emptied too soon")
	}
	now = now.AddDate(0, 0, 2)
	s.EmptyExpired(ctx)
	if len(cat.trash) != 0 || cat.photos["p1"] != nil {
		t.Fatal("not emptied")
	}
	if exists(filepath.Join(root, ".memries-trash/2024/a.jpg")) || exists(filepath.Join(s.ThumbRoot, "p1/256.jpg")) {
		t.Error("file or thumbnail left behind")
	}
}

func TestSetDateWritesTheFileThenIndexesIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stands in for exiftool")
	}
	s, cat, root, indexed := setup(t)
	cat.photos["p1"].TZOffset = 2 * 3600
	argsFile := filepath.Join(t.TempDir(), "args")
	fake := filepath.Join(t.TempDir(), "exiftool")
	write(t, fake, "#!/bin/sh\nprintf '%s\\n' \"$@\" > "+argsFile+"\n")
	if err := os.Chmod(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	s.Exiftool = fake

	if _, err := s.SetDate(context.Background(), "p1", "2024-05-04T18:30"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(b)
	for _, want := range []string{
		"-overwrite_original",
		"-EXIF:DateTimeOriginal=2024:05:04 18:30:00",
		"-EXIF:OffsetTimeOriginal=+02:00",
		filepath.Join(root, "2024/a.jpg"),
	} {
		if !strings.Contains(args, want+"\n") {
			t.Errorf("exiftool args lack %q:\n%s", want, args)
		}
	}
	info, err := os.Stat(filepath.Join(root, "2024/a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2024, 5, 4, 16, 30, 0, 0, time.UTC); !info.ModTime().Equal(want) {
		t.Errorf("mtime = %s, want %s", info.ModTime().UTC(), want)
	}
	if len(*indexed) != 1 {
		t.Errorf("indexed %v", *indexed)
	}
}

func TestSetDateRefusals(t *testing.T) {
	s, _, _, _ := setup(t)
	ctx := context.Background()
	if _, err := s.SetDate(ctx, "p1", "2024-05-04T18:30"); !errors.Is(err, ErrNoExiftool) {
		t.Errorf("no exiftool: %v", err)
	}
	s.Exiftool = "/bin/true"
	for _, bad := range []string{"yesterday", "2024-13-01T10:00", "3024-01-01T10:00"} {
		if _, err := s.SetDate(ctx, "p1", bad); !errors.Is(err, ErrBadDate) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := dateArgs(".gif", time.Now(), time.Now(), 0); !errors.Is(err, ErrNoDateTag) {
		t.Errorf("gif: %v", err)
	}
	video, _ := dateArgs(".MOV", time.Date(2024, 5, 4, 18, 30, 0, 0, time.UTC),
		time.Date(2024, 5, 4, 16, 30, 0, 0, time.UTC), 7200)
	if !strings.Contains(strings.Join(video, "|"), "-QuickTime:CreateDate=2024:05:04 16:30:00|") ||
		!strings.Contains(strings.Join(video, "|"), "-Keys:CreationDate=2024:05:04 18:30:00+02:00") {
		t.Errorf("video args = %v", video)
	}
}
