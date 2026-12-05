package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTrashTakesAPhotoOutUntilPurged(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.UpsertPhoto(ctx, photo("p1", "2024-05-04T12:00:00")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetFavorite(ctx, "u1", "p1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAlbumWithPhotos(ctx, "u1", "Trip", []string{"p1"}); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := s.TrashPhoto(ctx, "p1", "src/a.jpg", "/x/.memries-trash/a.jpg", at); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountPhotos(ctx); n != 0 {
		t.Errorf("library still counts %d", n)
	}
	items, err := s.ListTrash(ctx)
	if err != nil || len(items) != 1 || items[0].Photo.Key != "p1" || items[0].FromPath != "src/a.jpg" {
		t.Fatalf("trash = %+v, %v", items, err)
	}
	if exp, _ := s.ExpiredTrash(ctx, at); len(exp) != 0 {
		t.Error("expired at the moment it was deleted")
	}
	if exp, _ := s.ExpiredTrash(ctx, at.Add(time.Second)); len(exp) != 1 {
		t.Error("not expired after its time")
	}

	if err := s.PurgePhoto(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPhoto(ctx, "u1", "p1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("row survived: %v", err)
	}
	if _, err := s.GetTrash(ctx, "p1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("trash row survived: %v", err)
	}
	var left int
	_ = s.queryRow(ctx, `SELECT (SELECT COUNT(*) FROM favorites) + (SELECT COUNT(*) FROM album_photos)`).Scan(&left)
	if left != 0 {
		t.Errorf("%d favorite or album rows left", left)
	}
}
