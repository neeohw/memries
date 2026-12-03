// Package upload places a reader's file in the library (ADR 0033).
//
// The bytes land under the one Folder flagged accept_uploads, in
// upload/YYYY/MM/DD/ by the day the photo was taken, so the files on disk stay
// the library and the catalog stays a cache of them. The file is then indexed
// on its own, through the indexer binary, without a scan.
package upload

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/exif"
	"github.com/memries/memries/internal/index"
	"github.com/memries/memries/internal/sources"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/video"
)

// MaxBytes is the largest file accepted. Video is stored as uploaded and
// never transcoded (ADR 0029), so a phone clip of a few minutes is already
// hundreds of megabytes; two gibibytes leaves room for that and still bounds
// what one request can put on the card.
const MaxBytes int64 = 2 << 30

// incomingDir holds files while they are written, under upload/ so the final
// rename never crosses a filesystem. Nothing in it is ever named like media,
// so a scan walking past sees nothing to index.
const incomingDir = ".incoming"

// maxNameBytes bounds a file name; most filesystems stop at 255.
const maxNameBytes = 120

var (
	// ErrOff means no Folder accepts uploads.
	ErrOff = errors.New("uploads are off: an admin can turn them on for one folder")
	// ErrBadRequest is a missing session or an unusable file name.
	ErrBadRequest = errors.New("bad upload request")
	// ErrUnsupported is a file the indexer would not take, by extension or
	// by its first bytes.
	ErrUnsupported = errors.New("not a photo or video Memries can index")
	// ErrLengthRequired is a body of unknown size, which cannot be checked
	// against the cap or the free space before it is written.
	ErrLengthRequired = errors.New("upload needs a Content-Length")
	ErrTooLarge       = fmt.Errorf("file is larger than %d bytes", MaxBytes)
	ErrNoSpace        = errors.New("not enough free space for this file")
	// ErrIncomplete is a body that ended before its declared length.
	ErrIncomplete = errors.New("upload ended before the whole file arrived")
	// ErrNotIndexed is a file that was written and then could not be read
	// by the indexer. It is removed again, so it does not sit in the library
	// failing every scan.
	ErrNotIndexed = errors.New("file could not be read as a photo or video")
)

// Folder finds where uploads go: sources.Registry.
type Folder interface {
	UploadFolder(ctx context.Context) (id, root string, err error)
}

// Catalog is what an upload reads and writes in the database.
type Catalog interface {
	GetPhotoByHash(ctx context.Context, hash string) (*db.Photo, error)
	GetPhotoByPath(ctx context.Context, path string) (*db.Photo, error)
	StartUploadSession(ctx context.Context, ownerID, session string) (string, error)
	AddToUploadAlbum(ctx context.Context, albumKey, photoKey string) error
}

// FileIndexer indexes exactly the given keys: index.ExecRunner.
type FileIndexer interface {
	IndexFiles(ctx context.Context, keys []string) error
}

// Request is one file.
type Request struct {
	Owner   string
	Session string
	Name    string
	// Modified is the browser's File.lastModified: the best clue to when a
	// photo without EXIF was taken, since an upload has no birth time.
	Modified time.Time
	// Size is the declared Content-Length; -1 when unknown.
	Size int64
	Body io.Reader
}

// Result says where the file went.
type Result struct {
	Photo string `json:"photo"`
	// Path is below the Folder's root, e.g. upload/2026/05/04/IMG_1234.jpg.
	Path         string `json:"path,omitempty"`
	TakenAtLocal string `json:"taken_at_local,omitempty"`
	// Duplicate means the library already held these bytes: nothing was
	// written, and the existing photo joined the upload Album.
	Duplicate bool `json:"duplicate,omitempty"`
}

type Service struct {
	Folders Folder
	Catalog Catalog
	Indexer FileIndexer
	Log     *slog.Logger
	// FreeSpace overrides the disk check; tests set it.
	FreeSpace func(dir string) (uint64, error)
	// Probe overrides ffprobe; tests set it.
	Probe func(ctx context.Context, path string) (video.Info, error)

	// place serialises choosing a free name and renaming into it, so two
	// uploads of IMG_0001.jpg for the same day cannot pick the same name.
	place sync.Mutex
	queue batcher
}

// Enabled reports whether a Folder accepts uploads.
func (s *Service) Enabled(ctx context.Context) bool {
	_, _, err := s.Folders.UploadFolder(ctx)
	return err == nil
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Upload writes one file into the library and indexes it.
func (s *Service) Upload(ctx context.Context, req Request) (Result, error) {
	id, root, err := s.Folders.UploadFolder(ctx)
	if errors.Is(err, db.ErrNotFound) {
		return Result{}, ErrOff
	}
	if err != nil {
		return Result{}, err
	}
	name, err := CleanName(req.Name)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(req.Session) == "" {
		return Result{}, fmt.Errorf("%w: no upload session", ErrBadRequest)
	}
	switch {
	case req.Size < 0:
		return Result{}, ErrLengthRequired
	case req.Size > MaxBytes:
		return Result{}, ErrTooLarge
	}

	incoming := filepath.Join(root, sources.UploadDir, incomingDir)
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		return Result{}, err
	}
	// Twice the file: the copy being written, and room left for the
	// thumbnails and for whatever else this disk is doing.
	free := s.FreeSpace
	if free == nil {
		free = freeSpace
	}
	if avail, err := free(incoming); err == nil && avail < uint64(2*req.Size) {
		return Result{}, ErrNoSpace
	}

	// The first request of a session empties the reader's Last upload
	// Album, whatever becomes of this file.
	album, err := s.Catalog.StartUploadSession(ctx, req.Owner, req.Session)
	if err != nil {
		return Result{}, err
	}

	tmp, hash, err := receive(incoming, name, req)
	if err != nil {
		return Result{}, err
	}
	placed := false
	defer func() {
		if !placed {
			_ = os.Remove(tmp)
		}
	}()

	if existing, err := s.Catalog.GetPhotoByHash(ctx, hash); err == nil && existing.DeletedAt == nil {
		if err := s.Catalog.AddToUploadAlbum(ctx, album, existing.Key); err != nil {
			return Result{}, err
		}
		return Result{Photo: existing.Key, TakenAtLocal: existing.TakenAtLocal, Duplicate: true}, nil
	} else if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Result{}, err
	}

	modified := req.Modified
	if modified.IsZero() {
		modified = time.Now()
	}
	capture := s.captureTime(ctx, tmp, name, modified)
	// Stamped with the browser's time, so a later full scan of a file with
	// no EXIF resolves the same day this one is filed under.
	if err := os.Chtimes(tmp, modified, modified); err != nil {
		return Result{}, err
	}

	day := capture.TakenAtLocal
	if len(day) < 10 {
		return Result{}, fmt.Errorf("no capture date for %s", name)
	}
	rel := path.Join(sources.UploadDir, day[0:4], day[5:7], day[8:10])
	dir := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	final, err := s.moveIn(tmp, dir, name)
	if err != nil {
		return Result{}, err
	}
	placed = true
	rel = path.Join(rel, filepath.Base(final))
	key := id + "/" + rel

	ixErr := s.queue.index(s.Indexer, key)
	p, err := s.Catalog.GetPhotoByPath(ctx, key)
	if err != nil || p.DeletedAt != nil {
		_ = os.Remove(final)
		// The same bytes, uploaded twice at once: the other copy was
		// indexed first and this one is the duplicate.
		if same, err := s.Catalog.GetPhotoByHash(ctx, hash); err == nil && same.DeletedAt == nil {
			if err := s.Catalog.AddToUploadAlbum(ctx, album, same.Key); err != nil {
				return Result{}, err
			}
			return Result{Photo: same.Key, TakenAtLocal: same.TakenAtLocal, Duplicate: true}, nil
		}
		s.log().Warn("uploaded file not indexed; removed", "key", key, "err", ixErr)
		return Result{}, ErrNotIndexed
	}
	if err := s.Catalog.AddToUploadAlbum(ctx, album, p.Key); err != nil {
		return Result{}, err
	}
	s.log().Info("uploaded", "key", key, "photo", p.Key, "owner", req.Owner)
	return Result{Photo: p.Key, Path: rel, TakenAtLocal: p.TakenAtLocal}, nil
}

// receive streams the body into a temporary file, hashing as it goes, and
// checks the first bytes against the extension. The file is synced before it
// is handed back, so the rename that follows publishes a complete file.
func receive(dir, name string, req Request) (string, string, error) {
	f, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return "", "", err
	}
	tmp := f.Name()
	fail := func(err error) (string, string, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", "", err
	}
	h := sha256.New()
	head := &headWriter{limit: 64}
	n, err := io.Copy(io.MultiWriter(f, h, head), io.LimitReader(req.Body, req.Size+1))
	if err != nil {
		return fail(fmt.Errorf("%w: %v", ErrIncomplete, err))
	}
	switch {
	case n > req.Size:
		return fail(fmt.Errorf("%w: body is longer than its Content-Length", ErrBadRequest))
	case n < req.Size:
		return fail(ErrIncomplete)
	}
	if !MatchesExtension(name, head.buf) {
		return fail(fmt.Errorf("%w: %s does not start like a %s file", ErrUnsupported, name, path.Ext(name)))
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	return tmp, hex.EncodeToString(h.Sum(nil)), nil
}

// captureTime resolves the day a file is filed under the way the indexer
// will: EXIF or a video's own tags, then the browser's modification time.
func (s *Service) captureTime(ctx context.Context, tmp, name string, modified time.Time) index.Capture {
	info := storage.ObjectInfo{Key: name, ModTime: modified}
	if video.IsVideo(name) {
		probe := s.Probe
		if probe == nil {
			probe = video.Probe
		}
		v, err := probe(ctx, tmp)
		if err != nil {
			s.log().Warn("probe upload", "name", name, "err", err)
			return index.ResolveCaptureTime(exif.Result{}, info)
		}
		return index.ResolveVideoCaptureTime(v, info)
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return index.ResolveCaptureTime(exif.Result{}, info)
	}
	ex, _ := exif.ParseAny(data)
	return index.ResolveCaptureTime(ex, info)
}

// moveIn renames tmp into dir under name, or name-2, name-3… when a
// different file already has it.
func (s *Service) moveIn(tmp, dir, name string) (string, error) {
	s.place.Lock()
	defer s.place.Unlock()
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n < 10000; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		target := filepath.Join(dir, candidate)
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err := os.Rename(tmp, target); err != nil {
			return "", err
		}
		syncDir(dir)
		return target, nil
	}
	return "", fmt.Errorf("no free name for %s in %s", name, dir)
}

// syncDir makes the rename durable. Best effort: not every platform can
// sync a directory, and the file itself is already on disk.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// CleanName reduces an uploaded file name to a safe base name.
//
// The name is the one piece of user input that becomes a path, so it loses
// any directory part, leading dots, control characters and separators, and
// must keep an extension the indexer takes.
func CleanName(name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, "/")
	name = path.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" || name == "." {
		return "", fmt.Errorf("%w: no file name", ErrBadRequest)
	}
	if !index.IsMedia(name) {
		return "", fmt.Errorf("%w: %s", ErrUnsupported, path.Ext(name))
	}
	if len(name) > maxNameBytes {
		ext := path.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		stem = strings.ToValidUTF8(stem[:maxNameBytes-len(ext)], "")
		name = stem + ext
	}
	return name, nil
}

// MatchesExtension reports whether a file's first bytes are what its
// extension claims. A renamed file of another kind would be written and
// then fail the indexer, or worse, be served with the wrong type.
func MatchesExtension(name string, head []byte) bool {
	box := func() string {
		if len(head) < 8 {
			return ""
		}
		return string(head[4:8])
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF})
	case ".png":
		return bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n"))
	case ".gif":
		return bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))
	case ".webp":
		return len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP"
	case ".heic", ".heif":
		return box() == "ftyp"
	case ".mp4", ".m4v", ".mov":
		// QuickTime files from older cameras may open with an atom other
		// than ftyp; these are the ones a .mov is seen to start with.
		switch box() {
		case "ftyp", "moov", "mdat", "wide", "free", "skip", "pnot":
			return true
		}
		return false
	case ".webm":
		return bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3})
	}
	return false
}

// headWriter keeps the first bytes written to it.
type headWriter struct {
	limit int
	buf   []byte
}

func (h *headWriter) Write(p []byte) (int, error) {
	if room := h.limit - len(h.buf); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		h.buf = append(h.buf, p[:room]...)
	}
	return len(p), nil
}

// batcher runs one indexer child at a time and hands it every key that
// arrived while the last one ran. Three uploads in flight would otherwise be
// three children decoding at once, which is the memory pressure that moved
// indexing out of the server in the first place (ADR 0004).
type batcher struct {
	mu      sync.Mutex
	pending []waiter
	running bool
}

type waiter struct {
	key  string
	done chan error
}

// indexTimeout bounds one child: long enough for a poster frame from a
// large clip, short enough that a wedged ffmpeg does not hold uploads for
// ever.
const indexTimeout = 10 * time.Minute

func (b *batcher) index(idx FileIndexer, key string) error {
	w := waiter{key: key, done: make(chan error, 1)}
	b.mu.Lock()
	b.pending = append(b.pending, w)
	if !b.running {
		b.running = true
		go b.loop(idx)
	}
	b.mu.Unlock()
	// Not cancelled with the request: a reader who closes the tab after the
	// file was placed still gets it indexed, rather than an orphan on disk.
	return <-w.done
}

func (b *batcher) loop(idx FileIndexer) {
	for {
		b.mu.Lock()
		batch := b.pending
		b.pending = nil
		if len(batch) == 0 {
			b.running = false
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		keys := make([]string, len(batch))
		for n, w := range batch {
			keys[n] = w.key
		}
		ctx, cancel := context.WithTimeout(context.Background(), indexTimeout)
		err := idx.IndexFiles(ctx, keys)
		cancel()
		for _, w := range batch {
			w.done <- err
		}
	}
}
