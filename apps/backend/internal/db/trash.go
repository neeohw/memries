package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Trashed is a deleted item: a photo whose file sits in its Folder's
// `.memries-trash/` until it is restored or the trash is emptied (ADR 0035).
type Trashed struct {
	Photo     Photo     `json:"photo"`
	FromPath  string    `json:"from_path"`
	TrashPath string    `json:"trash_path"`
	TrashedAt time.Time `json:"trashed_at"`
}

// TrashPhoto records that a photo's file moved to trashPath and takes the
// photo out of the library, in one transaction. Its row, favorites and Album
// membership stay until PurgePhoto.
func (s *Store) TrashPhoto(ctx context.Context, key, fromPath, trashPath string, at time.Time) error {
	return s.tx(ctx, func(t *sql.Tx) error {
		if _, err := t.ExecContext(ctx, s.rebind(
			`INSERT INTO trash (photo_key, from_path, trash_path, trashed_at) VALUES (?, ?, ?, ?)`),
			key, fromPath, trashPath, micros(at)); err != nil {
			return err
		}
		_, err := t.ExecContext(ctx, s.rebind(
			`UPDATE photos SET deleted_at = ? WHERE key = ?`), micros(at), key)
		return err
	})
}

// ListTrash is every deleted item, most recently deleted first.
func (s *Store) ListTrash(ctx context.Context) ([]Trashed, error) {
	return s.readTrash(ctx, `ORDER BY t.trashed_at DESC`)
}

// ExpiredTrash is what was deleted before cutoff.
func (s *Store) ExpiredTrash(ctx context.Context, cutoff time.Time) ([]Trashed, error) {
	return s.readTrash(ctx, `WHERE t.trashed_at < ? ORDER BY t.trashed_at`, micros(cutoff))
}

// GetTrash is one deleted item.
func (s *Store) GetTrash(ctx context.Context, key string) (*Trashed, error) {
	items, err := s.readTrash(ctx, `WHERE t.photo_key = ?`, key)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return &items[0], nil
}

func (s *Store) readTrash(ctx context.Context, tail string, args ...any) ([]Trashed, error) {
	rows, err := s.query(ctx,
		`SELECT t.from_path, t.trash_path, t.trashed_at, t.photo_key FROM trash t `+tail, args...)
	if err != nil {
		return nil, err
	}
	type ref struct {
		item Trashed
		key  string
	}
	var refs []ref
	for rows.Next() {
		var r ref
		var at int64
		if err := rows.Scan(&r.item.FromPath, &r.item.TrashPath, &at, &r.key); err != nil {
			_ = rows.Close()
			return nil, err
		}
		r.item.TrashedAt = fromMicros(at)
		refs = append(refs, r)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := make([]Trashed, 0, len(refs))
	for _, r := range refs {
		p, err := s.readPhoto(ctx,
			`SELECT `+photoColumns+favoriteExpr+` FROM photos WHERE key = ?`, "", r.key)
		if errors.Is(err, ErrNotFound) {
			// The row went some other way; the file still needs emptying.
			p = &Photo{Key: r.key}
		} else if err != nil {
			return nil, err
		}
		r.item.Photo = *p
		out = append(out, r.item)
	}
	return out, nil
}

// UntrashPhoto forgets a deleted item once its file is back where it was. The
// indexer brings the row back to life when it reads the file again.
func (s *Store) UntrashPhoto(ctx context.Context, key string) error {
	_, err := s.exec(ctx, `DELETE FROM trash WHERE photo_key = ?`, key)
	return err
}

// PurgePhoto removes a photo for good: its row, everyone's favorite of it,
// its place in every Album, and its deleted-item record.
func (s *Store) PurgePhoto(ctx context.Context, key string) error {
	return s.tx(ctx, func(t *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM favorites WHERE photo_key = ?`,
			`DELETE FROM album_photos WHERE photo_key = ?`,
			`DELETE FROM trash WHERE photo_key = ?`,
			`DELETE FROM photos WHERE key = ?`,
		} {
			if _, err := t.ExecContext(ctx, s.rebind(q), key); err != nil {
				return err
			}
		}
		return nil
	})
}
