package db

import (
	"context"
	"time"
)

// MaxIndexFailures caps how many failures one run records.
//
// The list exists to name a handful of files a reader can go and look at. A
// run where thousands fail has one problem, not thousands, and writing a row
// per file would spend the card on saying so.
const MaxIndexFailures = 200

// maxIndexFailureError bounds the stored message. Some decoders are chatty,
// and the interface shows this on one line.
const maxIndexFailureError = 400

// IndexFailureFile and IndexFailureSource are the kinds of thing that can fail.
const (
	IndexFailureFile   = "file"
	IndexFailureSource = "source"
)

// IndexFailure is one thing the last run could not read.
type IndexFailure struct {
	Path     string    `json:"path"`
	Kind     string    `json:"kind"`
	Error    string    `json:"error"`
	FailedAt time.Time `json:"failed_at"`
}

// ClearIndexFailures empties the list, which a run does before it starts: what
// is in it always describes the most recent attempt.
func (s *Store) ClearIndexFailures(ctx context.Context) error {
	_, err := s.exec(ctx, `DELETE FROM index_failures`)
	return err
}

// RecordIndexFailure notes one unreadable file or folder.
//
// Upsert on the path rather than insert: a forced run over the same broken
// file should leave one row saying so, not two.
func (s *Store) RecordIndexFailure(ctx context.Context, path, kind, message string) error {
	if len(message) > maxIndexFailureError {
		message = message[:maxIndexFailureError] + "…"
	}
	if kind == "" {
		kind = IndexFailureFile
	}
	now := micros(time.Now().UTC())
	_, err := s.exec(ctx, `INSERT INTO index_failures (path, kind, error, failed_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET
		  kind = excluded.kind, error = excluded.error, failed_at = excluded.failed_at`,
		path, kind, message, now)
	return err
}

// CountIndexFailures is how many rows the list holds, which is what tells a
// run whether it has already said enough (see MaxIndexFailures).
func (s *Store) CountIndexFailures(ctx context.Context) (int, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM index_failures`).Scan(&n)
	return n, err
}

// ListIndexFailures returns the latest run's failures, newest first.
func (s *Store) ListIndexFailures(ctx context.Context, limit int) ([]IndexFailure, error) {
	if limit <= 0 || limit > MaxIndexFailures {
		limit = MaxIndexFailures
	}
	rows, err := s.query(ctx, `SELECT path, kind, error, failed_at FROM index_failures
		ORDER BY failed_at DESC, path ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]IndexFailure, 0, 8)
	for rows.Next() {
		var f IndexFailure
		var at int64
		if err := rows.Scan(&f.Path, &f.Kind, &f.Error, &at); err != nil {
			return nil, err
		}
		f.FailedAt = fromMicros(at)
		out = append(out, f)
	}
	return out, rows.Err()
}
