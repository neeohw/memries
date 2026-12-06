package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newSource(key string, accept bool) *Source {
	now := time.Now().UTC()
	return &Source{Key: key, Name: key, Type: "local", Location: "/photos/" + key,
		AcceptUploads: accept, CreatedAt: now, UpdatedAt: now}
}

func TestOneFolderAcceptsUploads(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if _, err := s.UploadSource(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no folder flagged: want ErrNotFound, got %v", err)
	}
	a, b := newSource("a", true), newSource("b", false)
	for _, src := range []*Source{a, b} {
		if err := s.CreateSource(ctx, src); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.UploadSource(ctx)
	if err != nil || got.Key != "a" {
		t.Fatalf("want a, got %+v, %v", got, err)
	}

	// Ticking the flag on another folder moves it.
	b.AcceptUploads = true
	if err := s.ReplaceSource(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UploadSource(ctx); got == nil || got.Key != "b" {
		t.Fatalf("want b after moving the flag, got %+v", got)
	}
	if a2, _ := s.GetSource(ctx, "a"); a2.AcceptUploads {
		t.Fatal("a still accepts uploads after b took the flag")
	}

	// A new folder created with the flag takes it too.
	if err := s.CreateSource(ctx, newSource("c", true)); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListSources(ctx)
	flagged := 0
	for _, src := range list {
		if src.AcceptUploads {
			flagged++
		}
	}
	if flagged != 1 {
		t.Fatalf("want one flagged folder, got %d", flagged)
	}
}

func TestUploadSessionReplacesTheLastUploadAlbum(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUpsert(t, s, photo("p1", "2026-05-04T10:00:00"), photo("p2", "2026-05-05T10:00:00"))

	first, err := s.StartUploadSession(ctx, "reader", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddToUploadAlbum(ctx, first, "p1"); err != nil {
		t.Fatal(err)
	}
	// Same session: the same Album, not emptied.
	again, err := s.StartUploadSession(ctx, "reader", "session-1")
	if err != nil || again != first {
		t.Fatalf("same session: want %s, got %s, %v", first, again, err)
	}
	if v, _ := s.GetAlbumView(ctx, "reader", first); v == nil || v.PhotoCount != 1 {
		t.Fatalf("same session emptied the album: %+v", v)
	}

	// A new session empties it and keeps the Album.
	next, err := s.StartUploadSession(ctx, "reader", "session-2")
	if err != nil || next != first {
		t.Fatalf("new session: want the same album %s, got %s, %v", first, next, err)
	}
	if err := s.AddToUploadAlbum(ctx, next, "p2"); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetAlbumView(ctx, "reader", next)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != UploadAlbumName || v.PhotoCount != 1 || v.PhotoIDs[0] != "p2" {
		t.Fatalf("want only p2 in %q, got %+v", UploadAlbumName, v)
	}

	// Another reader has an Album of their own.
	other, err := s.StartUploadSession(ctx, "someone-else", "session-2")
	if err != nil || other == first {
		t.Fatalf("readers share an upload album: %s, %v", other, err)
	}

	// An ordinary Album of the same name is not taken over.
	if _, err := s.CreateAlbum(ctx, "third", UploadAlbumName); err != nil {
		t.Fatal(err)
	}
	mine, err := s.StartUploadSession(ctx, "third", "s")
	if err != nil {
		t.Fatal(err)
	}
	albums, _ := s.ListAlbums(ctx, "third")
	if len(albums) != 2 || albums[0].ID != mine {
		t.Fatalf("want a separate upload album listed first, got %+v", albums)
	}
}

func TestKnownHashesNamesOnlyLivePhotos(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUpsert(t, s,
		photo("p1", "2026-05-04T10:00:00", func(p *Photo) { p.Hash = "aa" }),
		photo("p2", "2026-05-05T10:00:00", func(p *Photo) { p.Hash = "bb" }))
	if err := s.SoftDeletePhoto(ctx, "p2"); err != nil {
		t.Fatal(err)
	}
	got, err := s.KnownHashes(ctx, []string{"aa", "bb", "cc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "aa" {
		t.Fatalf("want [aa], got %v", got)
	}
	if got, err := s.KnownHashes(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no hashes: want an empty list, got %v, %v", got, err)
	}
}
