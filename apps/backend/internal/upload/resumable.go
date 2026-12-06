package upload

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/sources"
)

// An upload is begun once and filled in chunks, each appended at the offset
// the server says it has reached (ADR 0033). A phone browser freezes a tab it
// has put in the background and kills it when memory is short; with this, a
// file that was cut off continues from its last chunk instead of starting
// again, and a two-minute video is something a phone can finish.
//
// Everything about an upload in progress is on disk, beside its bytes in
// upload/.incoming/: <id>.part is the file so far, <id>.json what it is, who
// is sending it, and the hash of what has arrived. So a dropped connection,
// a frozen tab and a restarted server all lose nothing that was received.

// MaxChunkBytes bounds one Append. The client sends four mebibytes; the cap
// is there so one request cannot be the whole file by another route.
const MaxChunkBytes int64 = 64 << 20

// staleAfter is how long an upload nobody has added to is kept. Long enough
// for a phone left overnight, short enough that abandoned halves of videos
// do not fill the card.
const staleAfter = 48 * time.Hour

var (
	// ErrNoUpload is an id this server does not hold, or holds for someone
	// else: finished, cancelled, expired, or never begun. The client starts
	// the file again.
	ErrNoUpload = errors.New("no such upload")
)

// OffsetError is an Append at an offset other than the one the server has
// reached. Offset is the one to send from.
type OffsetError struct{ Offset int64 }

func (e *OffsetError) Error() string {
	return fmt.Sprintf("upload is at byte %d", e.Offset)
}

// Pending is an upload in progress as the client sees it.
type Pending struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
}

// pending is what <id>.json holds.
type pending struct {
	ID       string    `json:"id"`
	Owner    string    `json:"owner"`
	Session  string    `json:"session"`
	Album    string    `json:"album"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	// Folder and Root are the upload Folder when the upload began, so a
	// file finishes where it started even if the flag moved meanwhile.
	Folder string `json:"folder"`
	Root   string `json:"root"`
	// Received is the length of the file that the hash describes. The part
	// file may be longer after a crash between writing and saving this; it
	// is cut back to Received before anything is appended.
	Received int64 `json:"received"`
	// Hash is the SHA-256 state after Received bytes, so finishing never
	// reads the file again.
	Hash []byte `json:"hash"`
	// Head is the first bytes, for the check against the extension.
	Head []byte `json:"head"`
}

func (m *pending) view() Pending { return Pending{ID: m.ID, Offset: m.Received, Size: m.Size} }

// Begin starts an upload: every check that does not need the bytes, the
// session's Album, and an empty part file.
func (s *Service) Begin(ctx context.Context, req Request) (Pending, error) {
	folder, root, err := s.Folders.UploadFolder(ctx)
	if errors.Is(err, db.ErrNotFound) {
		return Pending{}, ErrOff
	}
	if err != nil {
		return Pending{}, err
	}
	name, err := CleanName(req.Name)
	if err != nil {
		return Pending{}, err
	}
	if !req.NoAlbum && strings.TrimSpace(req.Session) == "" {
		return Pending{}, fmt.Errorf("%w: no upload session", ErrBadRequest)
	}
	switch {
	case req.Size < 0:
		return Pending{}, ErrLengthRequired
	case req.Size > MaxBytes:
		return Pending{}, ErrTooLarge
	}
	incoming := filepath.Join(root, sources.UploadDir, incomingDir)
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		return Pending{}, err
	}
	s.expire(incoming)
	// Twice the file: the copy being written, and room left for the
	// thumbnails and for whatever else this disk is doing.
	free := s.FreeSpace
	if free == nil {
		free = freeSpace
	}
	if avail, err := free(incoming); err == nil && avail < uint64(2*req.Size) {
		return Pending{}, ErrNoSpace
	}
	// The first request of a session empties the reader's Last upload
	// Album, whatever becomes of this file. A sync upload has no Album.
	var album string
	if !req.NoAlbum {
		if album, err = s.Catalog.StartUploadSession(ctx, req.Owner, req.Session); err != nil {
			return Pending{}, err
		}
	}
	state, err := sha256.New().(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return Pending{}, err
	}
	m := &pending{
		ID: newID(), Owner: req.Owner, Session: req.Session, Album: album,
		Name: name, Size: req.Size, Modified: req.Modified,
		Folder: folder, Root: root, Hash: state,
	}
	f, err := os.OpenFile(partPath(incoming, m.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return Pending{}, err
	}
	_ = f.Close()
	if err := saveMeta(incoming, m); err != nil {
		_ = os.Remove(partPath(incoming, m.ID))
		return Pending{}, err
	}
	return m.view(), nil
}

// Status says how far an upload has got, for a client resuming it.
func (s *Service) Status(ctx context.Context, owner, id string) (Pending, error) {
	unlock := s.lock(id)
	defer unlock()
	_, m, err := s.load(ctx, owner, id)
	if err != nil {
		return Pending{}, err
	}
	return m.view(), nil
}

// Append adds n bytes of body at offset. It answers the new position, and a
// Result once the last byte has arrived and the file is in the library.
//
// Whatever part of the chunk arrives is kept, even when the connection drops
// in the middle of it: the next Append, or Status, starts from there.
func (s *Service) Append(ctx context.Context, owner, id string, offset int64, body io.Reader, n int64) (Pending, *Result, error) {
	unlock := s.lock(id)
	defer unlock()
	incoming, m, err := s.load(ctx, owner, id)
	if err != nil {
		return Pending{}, nil, err
	}
	switch {
	case offset != m.Received:
		return m.view(), nil, &OffsetError{Offset: m.Received}
	case n < 0:
		return m.view(), nil, ErrLengthRequired
	case n > MaxChunkBytes, offset+n > m.Size:
		return m.view(), nil, fmt.Errorf("%w: chunk of %d bytes at %d does not fit a file of %d",
			ErrBadRequest, n, offset, m.Size)
	}

	h := sha256.New()
	if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(m.Hash); err != nil {
		return m.view(), nil, err
	}
	tmp := partPath(incoming, id)
	f, err := os.OpenFile(tmp, os.O_WRONLY, 0)
	if err != nil {
		return m.view(), nil, err
	}
	// Cut back to what the hash describes: a crash after writing and before
	// saving left bytes the hash has not seen.
	if err := f.Truncate(m.Received); err != nil {
		_ = f.Close()
		return m.view(), nil, err
	}
	if _, err := f.Seek(m.Received, io.SeekStart); err != nil {
		_ = f.Close()
		return m.view(), nil, err
	}
	head := &headKeeper{buf: m.Head, limit: 64}
	got, copyErr := io.Copy(io.MultiWriter(f, h, head), io.LimitReader(body, n))
	closeErr := f.Close()
	if closeErr != nil && copyErr == nil {
		copyErr = closeErr
	}
	if got > 0 {
		state, err := h.(encoding.BinaryMarshaler).MarshalBinary()
		if err != nil {
			return m.view(), nil, err
		}
		m.Received += got
		m.Hash, m.Head = state, head.buf
		if err := saveMeta(incoming, m); err != nil {
			return m.view(), nil, err
		}
	}
	if copyErr != nil {
		return m.view(), nil, fmt.Errorf("%w: %v", ErrIncomplete, copyErr)
	}
	if got < n {
		return m.view(), nil, ErrIncomplete
	}
	if m.Received < m.Size {
		return m.view(), nil, nil
	}

	// The last byte is in. Whatever finish decides, this upload is over.
	_ = os.Remove(metaPath(incoming, id))
	res, err := s.finish(ctx, m, tmp, hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return m.view(), nil, err
	}
	return m.view(), &res, nil
}

// Cancel drops an upload in progress and what it had received.
func (s *Service) Cancel(ctx context.Context, owner, id string) error {
	unlock := s.lock(id)
	defer unlock()
	incoming, _, err := s.load(ctx, owner, id)
	if err != nil {
		return err
	}
	_ = os.Remove(partPath(incoming, id))
	return os.Remove(metaPath(incoming, id))
}

// load reads an upload's record. Another reader's upload is ErrNoUpload,
// not a refusal: an id says nothing about whose it is.
func (s *Service) load(ctx context.Context, owner, id string) (string, *pending, error) {
	if !validID(id) {
		return "", nil, ErrNoUpload
	}
	_, root, err := s.Folders.UploadFolder(ctx)
	if err != nil {
		return "", nil, ErrNoUpload
	}
	incoming := filepath.Join(root, sources.UploadDir, incomingDir)
	b, err := os.ReadFile(metaPath(incoming, id))
	if err != nil {
		return "", nil, ErrNoUpload
	}
	var m pending
	if err := json.Unmarshal(b, &m); err != nil || m.ID != id || m.Owner != owner {
		return "", nil, ErrNoUpload
	}
	if _, err := os.Stat(partPath(incoming, id)); err != nil {
		return "", nil, ErrNoUpload
	}
	return incoming, &m, nil
}

// saveMeta replaces <id>.json in one rename, so a crash leaves the old
// record or the new one and never half of either.
func saveMeta(incoming string, m *pending) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := metaPath(incoming, m.ID) + ".new"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, metaPath(incoming, m.ID))
}

// expire removes uploads nobody has added to for staleAfter. Called when an
// upload begins, which is often enough: an idle server collects nothing,
// and has nothing new to make room for either.
func (s *Service) expire(incoming string) {
	entries, err := os.ReadDir(incoming)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleAfter)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(incoming, e.Name()))
	}
}

// lock serialises everything done to one upload, so two Appends at the same
// offset cannot both write. Uploads do not wait on each other.
func (s *Service) lock(id string) func() {
	v, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// validID keeps an id from the URL out of the filesystem unless it is one
// this server could have made.
func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

func partPath(incoming, id string) string { return filepath.Join(incoming, id+".part") }
func metaPath(incoming, id string) string { return filepath.Join(incoming, id+".json") }

// headKeeper keeps the first bytes of the file across chunks.
type headKeeper struct {
	buf   []byte
	limit int
}

func (h *headKeeper) Write(p []byte) (int, error) {
	if room := h.limit - len(h.buf); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		h.buf = append(append([]byte(nil), h.buf...), p[:room]...)
	}
	return len(p), nil
}
