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
	"github.com/memries/memries/internal/fingerprint"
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
	KnownHashes(ctx context.Context, hashes []string) ([]string, error)
	GetPhotoByFingerprint(ctx context.Context, fingerprint string) (*db.Photo, error)
	MovePhotoMemberships(ctx context.Context, from, to string) error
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
	// NoAlbum is a sync client's upload (ADR 0034): it joins no Album and
	// needs no session. A sync every fifteen minutes would otherwise keep
	// emptying the reader's Last upload.
	NoAlbum bool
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
	// Retire moves a photo to the deleted items: library.Service.Delete.
	// An upload that carries the location a copy already in the library
	// lacks takes that copy's place, and the copy goes here (ADR 0036). Nil
	// leaves the copy where it is.
	Retire func(ctx context.Context, key string) error

	// place serialises choosing a free name and renaming into it, so two
	// uploads of IMG_0001.jpg for the same day cannot pick the same name.
	place sync.Mutex
	queue batcher
	// locks holds one mutex per upload id (resumable.go).
	locks sync.Map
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

// Upload writes one whole file into the library and indexes it: Begin and
// one Append of the whole body. For a client that cannot resume, or a
// script.
func (s *Service) Upload(ctx context.Context, req Request) (Result, error) {
	p, err := s.Begin(ctx, req)
	if err != nil {
		return Result{}, err
	}
	_, res, err := s.Append(ctx, req.Owner, p.ID, 0, req.Body, req.Size)
	if err != nil {
		// Nothing resumes a one-shot upload, so what arrived goes now
		// rather than when it expires.
		_ = s.Cancel(ctx, req.Owner, p.ID)
		return Result{}, err
	}
	if res == nil {
		_ = s.Cancel(ctx, req.Owner, p.ID)
		return Result{}, ErrIncomplete
	}
	return *res, nil
}

// finish files a complete upload: refuse it, recognise it as a duplicate,
// or place it under upload/YYYY/MM/DD/, index it and add it to the Album.
// tmp is removed on every path that does not place it.
func (s *Service) finish(ctx context.Context, m *pending, tmp, hash string) (Result, error) {
	placed := false
	defer func() {
		if !placed {
			_ = os.Remove(tmp)
		}
	}()
	name, album := m.Name, m.Album

	if !MatchesExtension(name, m.Head) {
		return Result{}, fmt.Errorf("%w: %s does not start like a %s file", ErrUnsupported, name, path.Ext(name))
	}
	if existing, err := s.Catalog.GetPhotoByHash(ctx, hash); err == nil && existing.DeletedAt == nil {
		if err := s.addToAlbum(ctx, album, existing.Key); err != nil {
			return Result{}, err
		}
		return Result{Photo: existing.Key, TakenAtLocal: existing.TakenAtLocal, Duplicate: true}, nil
	} else if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Result{}, err
	}

	modified := m.Modified
	if modified.IsZero() {
		modified = time.Now()
	}
	d := s.describe(ctx, tmp, name, modified)
	capture := d.capture

	// Not these bytes, but perhaps this photo with other metadata: in
	// practice a copy Android handed out with the location zeroed (ADR
	// 0036). The copy with a location is the one to keep. If the library's
	// has one, or this upload has none, the library's stands — and so does
	// one in any Folder but this one: an upload replaces an upload, never a
	// file in a Folder the admin manages.
	var poorer *db.Photo
	if same, err := s.Catalog.GetPhotoByFingerprint(ctx, d.fingerprint); err == nil {
		uploaded := strings.HasPrefix(same.Storage.Path, m.Folder+"/")
		if !d.located || located(same.EXIF.GPS) || !uploaded {
			if err := s.addToAlbum(ctx, album, same.Key); err != nil {
				return Result{}, err
			}
			return Result{Photo: same.Key, TakenAtLocal: same.TakenAtLocal, Duplicate: true}, nil
		}
		poorer = same
	} else if !errors.Is(err, db.ErrNotFound) {
		return Result{}, err
	}
	// Stamped with the browser's time, so a later full scan of a file with
	// no EXIF resolves the same day this one is filed under.
	if err := os.Chtimes(tmp, modified, modified); err != nil {
		return Result{}, err
	}
	if err := syncFile(tmp); err != nil {
		return Result{}, err
	}

	day := capture.TakenAtLocal
	if len(day) < 10 {
		return Result{}, fmt.Errorf("no capture date for %s", name)
	}
	rel := path.Join(sources.UploadDir, day[0:4], day[5:7], day[8:10])
	dir := filepath.Join(m.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	final, err := s.moveIn(tmp, dir, name)
	if err != nil {
		return Result{}, err
	}
	placed = true
	rel = path.Join(rel, filepath.Base(final))
	key := m.Folder + "/" + rel

	// From here the file is in the library and the indexer runs whatever the
	// request does, so what follows outlives the request too. A phone that
	// drops the connection while a long video indexes would otherwise fail
	// the lookup below, and the file would be removed under a row the
	// indexer had just written: a photo on the timeline with no file.
	ctx = context.WithoutCancel(ctx)
	ixErr := s.queue.index(s.Indexer, key)
	p, err := s.Catalog.GetPhotoByPath(ctx, key)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		// The catalog could not say. The file stays: the next scan reads it.
		return Result{}, err
	}
	if err != nil || p.DeletedAt != nil {
		_ = os.Remove(final)
		// The same bytes, uploaded twice at once: the other copy was
		// indexed first and this one is the duplicate.
		if same, err := s.Catalog.GetPhotoByHash(ctx, hash); err == nil && same.DeletedAt == nil {
			if err := s.addToAlbum(ctx, album, same.Key); err != nil {
				return Result{}, err
			}
			return Result{Photo: same.Key, TakenAtLocal: same.TakenAtLocal, Duplicate: true}, nil
		}
		s.log().Warn("uploaded file not indexed; removed", "key", key, "err", ixErr)
		return Result{}, ErrNotIndexed
	}
	if err := s.addToAlbum(ctx, album, p.Key); err != nil {
		return Result{}, err
	}
	if poorer != nil && poorer.Key != p.Key {
		s.supersede(ctx, poorer, p)
	}
	s.log().Info("uploaded", "key", key, "photo", p.Key, "owner", m.Owner)
	return Result{Photo: p.Key, Path: rel, TakenAtLocal: p.TakenAtLocal}, nil
}

// addToAlbum puts a photo in the upload's Album, if it has one: a sync
// client's upload has none.
func (s *Service) addToAlbum(ctx context.Context, album, photo string) error {
	if album == "" {
		return nil
	}
	return s.Catalog.AddToUploadAlbum(ctx, album, photo)
}

// MaxKnown is how many hashes one Known call may ask about.
const MaxKnown = 1000

// Known returns those of hashes the library already holds, so a sync client
// can skip a file before sending it (ADR 0034). The duplicate check on
// arrival stays the guard; this only saves the upstream. Each hash is
// lowercase hex SHA-256, as the catalog stores it.
func (s *Service) Known(ctx context.Context, hashes []string) ([]string, error) {
	if len(hashes) > MaxKnown {
		return nil, fmt.Errorf("%w: at most %d hashes at once", ErrBadRequest, MaxKnown)
	}
	for _, h := range hashes {
		if !isHash(h) {
			return nil, fmt.Errorf("%w: %q is not a lowercase hex SHA-256", ErrBadRequest, h)
		}
	}
	return s.Catalog.KnownHashes(ctx, hashes)
}

func isHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func syncFile(name string) error {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// captureTime resolves the day a file is filed under the way the indexer
// will: EXIF or a video's own tags, then the browser's modification time.
// described is what finish needs to know about a file before placing it.
type described struct {
	capture index.Capture
	// fingerprint is what it shows without its metadata, "" when not
	// computed for its format (ADR 0036).
	fingerprint string
	// located says it records where it was taken.
	located bool
}

func (s *Service) describe(ctx context.Context, tmp, name string, modified time.Time) described {
	info := storage.ObjectInfo{Key: name, ModTime: modified}
	var d described
	if f, err := os.Open(tmp); err == nil {
		d.fingerprint, _ = fingerprint.Of(f, name)
		f.Close()
	}
	if video.IsVideo(name) {
		probe := s.Probe
		if probe == nil {
			probe = video.Probe
		}
		v, err := probe(ctx, tmp)
		if err != nil {
			s.log().Warn("probe upload", "name", name, "err", err)
			d.capture = index.ResolveCaptureTime(exif.Result{}, info)
			return d
		}
		d.capture = index.ResolveVideoCaptureTime(v, info)
		d.located = v.Located
		return d
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		d.capture = index.ResolveCaptureTime(exif.Result{}, info)
		return d
	}
	ex, _ := exif.ParseAny(data)
	d.capture = index.ResolveCaptureTime(ex, info)
	d.located = located(ex.EXIF.GPS)
	return d
}

// located says a position is somewhere. A zeroed GPS block reads as 0,0,
// which is the copy Android hands out, not a photo taken off Ghana.
func located(g *db.GPS) bool {
	return g != nil && exif.Plausible(g.Lat, g.Lon)
}

// supersede gives the new upload the place of a copy that showed the same
// but did not say where it was taken: its Albums and hearts, and then the
// copy goes to the deleted items, where an admin can still restore it for
// sixty days (ADR 0036). Neither step can fail the upload, which is filed
// by now; a copy left behind is a duplicate, not a loss.
func (s *Service) supersede(ctx context.Context, poorer, richer *db.Photo) {
	if err := s.Catalog.MovePhotoMemberships(ctx, poorer.Key, richer.Key); err != nil {
		s.log().Warn("move albums and favorites to the copy with a location",
			"from", poorer.Key, "to", richer.Key, "err", err)
		return
	}
	if s.Retire == nil {
		return
	}
	if err := s.Retire(ctx, poorer.Key); err != nil {
		s.log().Warn("retire the copy without a location", "photo", poorer.Key,
			"path", poorer.Storage.Path, "err", err)
		return
	}
	s.log().Info("replaced a copy without a location", "old", poorer.Key,
		"path", poorer.Storage.Path, "new", richer.Key)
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

// IndexFile indexes one file through the same queue uploads use, so the
// server never runs two indexer children of its own at once. A date edit and
// a restored deleted item come this way too (ADR 0035).
func (s *Service) IndexFile(key string) error {
	return s.queue.index(s.Indexer, key)
}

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
