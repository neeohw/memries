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

func TestGetPhotoByFingerprintFindsTheOldestLiveCopy(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	old := photo("old", "2026-10-25T14:26:10", func(p *Photo) {
		p.Hash, p.Fingerprint = "aa", "ff"
		p.ImportedAt = time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	})
	gone := photo("gone", "2026-10-25T14:26:10", func(p *Photo) {
		p.Hash, p.Fingerprint = "bb", "ff"
		p.ImportedAt = time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	})
	blank := photo("blank", "2026-10-25T14:26:10", func(p *Photo) { p.Hash = "cc" })
	mustUpsert(t, s, old, gone, blank)
	if err := s.SoftDeletePhoto(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPhotoByFingerprint(ctx, "ff")
	if err != nil || got.Key != "old" || got.Fingerprint != "ff" {
		t.Fatalf("want old, got %+v, %v", got, err)
	}
	// No fingerprint is "not computed", never a match for every such row.
	if _, err := s.GetPhotoByFingerprint(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty fingerprint: want ErrNotFound, got %v", err)
	}
}

func TestMovePhotoMembershipsHandsAlbumsAndHeartsOver(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUpsert(t, s,
		photo("poor", "2026-10-25T14:26:10", func(p *Photo) { p.Hash = "aa" }),
		photo("rich", "2026-10-25T14:26:10", func(p *Photo) { p.Hash = "bb" }))
	me, err := s.UpsertUserByEmail(ctx, "me@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	you, err := s.UpsertUserByEmail(ctx, "you@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	both, err := s.CreateAlbumWithPhotos(ctx, me.Key, "both", []string{"poor", "rich"})
	if err != nil {
		t.Fatal(err)
	}
	only, err := s.CreateAlbumWithPhotos(ctx, me.Key, "only poor", []string{"poor"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct{ user, photo string }{{me.Key, "poor"}, {you.Key, "poor"}, {you.Key, "rich"}} {
		if _, err := s.SetFavorite(ctx, f.user, f.photo, true); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.MovePhotoMemberships(ctx, "poor", "rich"); err != nil {
		t.Fatal(err)
	}

	for _, a := range []*AlbumView{both, only} {
		d, err := s.GetAlbumView(ctx, me.Key, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Photos) != 1 || d.Photos[0].Key != "rich" {
			t.Fatalf("album %s: want [rich], got %d photos", a.Name, len(d.Photos))
		}
	}
	for _, u := range []string{me.Key, you.Key} {
		for key, want := range map[string]bool{"rich": true, "poor": false} {
			p, err := s.GetPhoto(ctx, u, key)
			if err != nil {
				t.Fatal(err)
			}
			if p.Favorite != want {
				t.Fatalf("%s favorite of %s: %v, want %v", u, key, p.Favorite, want)
			}
		}
	}
}
