package index

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/exif"
	"github.com/memries/memries/internal/fingerprint"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/thumb"
	"github.com/memries/memries/internal/video"
)

type PhotoRepository interface {
	GetPhoto(ctx context.Context, viewer, key string) (*db.Photo, error)
	GetPhotoByHash(ctx context.Context, hash string) (*db.Photo, error)
	GetPhotoByPath(ctx context.Context, path string) (*db.Photo, error)
	UpsertPhoto(ctx context.Context, p *db.Photo) error
	UpdateIndexedPhoto(ctx context.Context, p *db.Photo) error
	ListPhotoStorage(ctx context.Context) ([]db.PhotoStorageRef, error)
	SoftDeletePhoto(ctx context.Context, key string) error
}

// FailureLog records what a run could not read, so the interface can name the
// files rather than only counting them (ADR 0023).
//
// Separate from PhotoRepository because it is optional: a run with no log
// still indexes, it just cannot report afterwards. cmd/indexer always passes
// one.
type FailureLog interface {
	ClearIndexFailures(ctx context.Context) error
	RecordIndexFailure(ctx context.Context, path, kind, message string) error
}

type Indexer struct {
	Store    storage.Storage
	DB       PhotoRepository
	Failures FailureLog
	Thumb    *thumb.Generator
	Log      *slog.Logger

	// content serialises the catalog decision for one photo. Overlapping
	// Sources hand the same bytes to two workers at once, and both would
	// otherwise find no row and each create one — same hash, so same row,
	// written twice with whichever Original finished last.
	content [contentShards]sync.Mutex
}

// contentShards is a fixed number of locks rather than one per hash: a run
// over a large library would otherwise keep a mutex for every photo in it,
// and two unrelated photos waiting on each other costs nothing worth saving.
const contentShards = 64

// lockContent takes the lock for a content hash and returns its release.
func (i *Indexer) lockContent(hash string) func() {
	m := &i.content[contentShard(hash)]
	m.Lock()
	return m.Unlock
}

func contentShard(hash string) int {
	h := 0
	for n := 0; n < len(hash) && n < 8; n++ {
		h = h*31 + int(hash[n])
	}
	return h & (contentShards - 1)
}

// noteFailure records one unreadable file or folder, up to a cap.
//
// Past the cap it stops writing rows and says so once. A run where thousands
// of files fail has one problem, not thousands, and the list exists to name a
// handful someone can go and look at.
func (i *Indexer) noteFailure(ctx context.Context, recorded *int, path, kind string, cause error) {
	if i.Failures == nil {
		return
	}
	if *recorded >= db.MaxIndexFailures {
		if *recorded == db.MaxIndexFailures {
			*recorded++
			i.Log.Warn("too many failures to list them all",
				"recorded", db.MaxIndexFailures)
		}
		return
	}
	if err := i.Failures.RecordIndexFailure(ctx, path, kind, cause.Error()); err != nil {
		i.Log.Error("record index failure", "path", path, "err", err)
		return
	}
	*recorded++
}

type Options struct {
	// Prefixes are the storage roots to walk (one per Source). Empty walks
	// nothing but still prunes the Owner's Photos whose files are gone.
	Prefixes    []string
	Concurrency int
	Force       bool // reindex even if size, mtime, and hash are unchanged
	OnProgress  func(Result)
}

func (i *Indexer) Run(ctx context.Context, opts Options) (Result, error) {
	var res Result
	var mu sync.Mutex
	report := func() {
		if opts.OnProgress == nil {
			return
		}
		mu.Lock()
		snapshot := res
		mu.Unlock()
		opts.OnProgress(snapshot)
	}

	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}

	// recorded counts the rows this run has written, under `mu` with the
	// counters it belongs beside.
	recorded := 0
	if i.Failures != nil {
		// Cleared here, by the run that is about to replace them: what the
		// list holds always describes the most recent attempt (ADR 0023).
		if err := i.Failures.ClearIndexFailures(ctx); err != nil {
			i.Log.Error("clear index failures", "err", err)
		}
	}

	var objects []storage.ObjectInfo
	seen := map[string]bool{}
	var unreadable []string
	var walkErrs []error
	for _, prefix := range opts.Prefixes {
		err := i.Store.Walk(ctx, prefix, func(o storage.ObjectInfo) error {
			if !isMedia(o.Key) {
				return nil
			}
			objects = append(objects, o)
			seen[o.Key] = true
			mu.Lock()
			res.Discovered++
			mu.Unlock()
			report()
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			// One unreachable Source (NAS asleep, bad password) must not
			// fail the others or prune what it holds.
			i.Log.Error("walk source", "prefix", prefix, "err", err)
			unreadable = append(unreadable, prefix)
			walkErrs = append(walkErrs, fmt.Errorf("%s: %w", prefix, err))
			mu.Lock()
			res.Failed++
			i.noteFailure(ctx, &recorded, prefix, db.IndexFailureSource, err)
			mu.Unlock()
			report()
		}
	}
	if len(opts.Prefixes) > 0 && len(unreadable) == len(opts.Prefixes) {
		return res, errors.Join(walkErrs...)
	}

	pa := pass{force: opts.Force, seen: seen, unreadable: unreadable}

	jobs := make(chan storage.ObjectInfo, opts.Concurrency*2)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		defer close(jobs)
		for _, o := range objects {
			select {
			case jobs <- o:
			case <-gctx.Done():
				return gctx.Err()
			}
		}
		return nil
	})
	for w := 0; w < opts.Concurrency; w++ {
		g.Go(func() error {
			for o := range jobs {
				skipped, err := i.indexOne(gctx, o, pa)
				mu.Lock()
				res.Processed++
				if err != nil {
					res.Failed++
					i.noteFailure(gctx, &recorded, o.Key, db.IndexFailureFile, err)
				} else if skipped {
					res.Skipped++
				} else {
					res.Indexed++
				}
				mu.Unlock()
				if err != nil {
					i.Log.Error("index", "key", o.Key, "err", err)
				}
				report()
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return res, err
	}
	// After relocating paths for rediscovered content, soft-delete rows whose
	// original file is still missing so /api/original stops 500ing on ghosts.
	if err := i.pruneMissingOriginals(ctx, seen, unreadable); err != nil {
		i.Log.Error("prune missing", "err", err)
	}
	return res, nil
}

// IndexKeys indexes exactly these files: no walk, no prune, and the failure
// list of the last run left alone. It is how an upload appears without a scan
// (ADR 0033) — a walk of every Folder to find one new file is the cost the
// per-file path exists to avoid.
//
// Each key is answered on its own, in order, so one bad file does not hide
// what happened to the others. The files are told apart from a run's: this
// writes no run row and no progress.
func (i *Indexer) IndexKeys(ctx context.Context, keys []string) []error {
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		seen[k] = true
	}
	pa := pass{force: false, seen: seen}
	errs := make([]error, len(keys))
	for n, key := range keys {
		if !isMedia(key) {
			errs[n] = fmt.Errorf("%s: not a photo or video", key)
			continue
		}
		info, err := i.Store.Stat(ctx, key)
		if err != nil {
			errs[n] = err
			continue
		}
		info.Key = key
		if _, err := i.indexOne(ctx, info, pa); err != nil {
			errs[n] = err
		}
	}
	return errs
}

// pass is what one run knows that a single file's decisions depend on.
//
// seen and unreadable are complete before the first worker starts — the walk
// of every prefix finishes first — so they are read-only here and shared
// without a lock.
type pass struct {
	force bool
	// seen is every media key this run's walk found.
	seen map[string]bool
	// unreadable are the prefixes whose walk failed. Nothing under them is
	// known to be absent, only unknown: a sleeping NAS, a bad password.
	unreadable []string
}

// reachable reports whether the library still holds path. Answered from the
// walk rather than with a Stat, because the question is asked about a path
// this run has already been past and a Stat on a network Source is not free.
func (p pass) reachable(path string) bool {
	return p.seen[path] || underAny(path, p.unreadable)
}

func (i *Indexer) indexOne(ctx context.Context, info storage.ObjectInfo, pa pass) (bool, error) {
	key := info.Key
	byPath, err := lookupPhoto(i.DB.GetPhotoByPath(ctx, key))
	if err != nil {
		return false, err
	}
	// Remote Sources make every byte expensive: trust size + mtime like rsync.
	// A row from before fingerprints is read once more to get one (ADR 0036).
	if !pa.force && byPath != nil && byPath.DeletedAt == nil && unchangedOnDisk(byPath, info) &&
		i.Thumb.HasAll(expectedThumbs(key, byPath.Thumbs)...) &&
		(byPath.Fingerprint != "" || !fingerprint.Supports(key)) {
		return true, nil
	}

	facts, err := i.gather(ctx, info)
	if err != nil {
		return false, err
	}
	return i.record(ctx, info, pa, byPath, facts)
}

// facts is what one file says about itself, before the catalog has a say.
//
// Both kinds of media fill the same struct, so identity, dedup, the skip path
// and the row write are one piece of code: what differs between a photo and a
// clip is how these are read, not what is done with them (ADR 0029).
type facts struct {
	hash string
	// fingerprint is what the file shows without its metadata, "" for a
	// format it is not computed for (ADR 0036).
	fingerprint string
	size        int64
	capture     Capture
	mime        string
	kind        string
	durationMS  int64
	orientation int
	exif        db.EXIF
	// thumbSource is the image the ladder is built from: the original bytes
	// for a photo, the poster frame for a clip. Nil when none could be made,
	// which is a row without thumbs rather than a failure.
	thumbSource []byte
	// sizes is the ladder to write.
	sizes []int
}

func (i *Indexer) gather(ctx context.Context, info storage.ObjectInfo) (facts, error) {
	if video.IsVideo(info.Key) {
		return i.gatherVideo(ctx, info)
	}
	return i.gatherPhoto(ctx, info)
}

func (i *Indexer) gatherPhoto(ctx context.Context, info storage.ObjectInfo) (facts, error) {
	data, err := i.read(ctx, info.Key)
	if err != nil {
		return facts{}, err
	}
	sum := sha256.Sum256(data)
	// A file that is not what its name says simply has no fingerprint.
	fp, _ := fingerprint.Of(bytes.NewReader(data), info.Key)

	var exifRes exif.Result
	// ParseAny picks the reader by sniffing the bytes: a HEIC keeps its EXIF
	// in an item that can sit past the JPEG window, so it needs the whole
	// buffer (ADR 0026).
	if r, err := exif.ParseAny(data); err == nil {
		exifRes = r
	}
	// A HEIC also needs the display rendition: the viewer cannot open the
	// original in Chrome or Firefox (ADR 0025).
	sizes := thumb.Sizes
	if !IsWebSafe(info.Key) {
		sizes = thumb.SizesWithDisplay
	}
	return facts{
		hash:        hex.EncodeToString(sum[:]),
		fingerprint: fp,
		size:        int64(len(data)),
		capture:     ResolveCaptureTime(exifRes, info),
		mime:        mediaMIME(info.Key),
		kind:        db.KindPhoto,
		orientation: exifRes.Orientation,
		exif:        exifRes.EXIF,
		thumbSource: data,
		sizes:       sizes,
	}, nil
}

// gatherVideo never holds the clip in memory. A phone shoots hundreds of
// megabytes a minute — one of this library's is 528MB — and four index
// workers reading those into RAM would take a 1.9GB box out (ADR 0029). The
// hash is streamed, and ffmpeg is handed the path.
func (i *Indexer) gatherVideo(ctx context.Context, info storage.ObjectInfo) (facts, error) {
	hash, fp, size, err := i.hashStream(ctx, info.Key)
	if err != nil {
		return facts{}, err
	}
	f := facts{
		hash:        hash,
		fingerprint: fp,
		size:        size,
		capture:     ResolveCaptureTime(exif.Result{}, info),
		mime:        mediaMIME(info.Key),
		kind:        db.KindVideo,
		orientation: 1,
		sizes:       thumb.Sizes,
	}

	path, ok := i.localPath(ctx, info.Key)
	if !ok {
		// A Source with no path on this machine — WebDAV today. The clip is
		// still worth a row: it plays, it sorts by file time, and it simply
		// has no poster until there is a reason to download one.
		i.Log.Warn("video indexed without a poster frame", "key", info.Key,
			"why", "this source has no local path")
		return f, nil
	}

	probe, err := video.Probe(ctx, path)
	if err != nil {
		return facts{}, fmt.Errorf("probe: %w", err)
	}
	f.capture = ResolveVideoCaptureTime(probe, info)
	f.durationMS = probe.DurationMS
	f.exif.Camera = probe.Camera
	if probe.Located {
		f.exif.GPS = &db.GPS{Lat: probe.Lat, Lon: probe.Lon}
	}

	poster, err := video.Poster(ctx, path, probe)
	if err != nil {
		return facts{}, fmt.Errorf("poster: %w", err)
	}
	f.thumbSource = poster
	return f, nil
}

// localPath asks the store for a path ffmpeg can open.
func (i *Indexer) localPath(ctx context.Context, key string) (string, bool) {
	pather, ok := i.Store.(interface {
		LocalPath(context.Context, string) (string, bool)
	})
	if !ok {
		return "", false
	}
	return pather.LocalPath(ctx, key)
}

// hashStream reads the file once without holding it, which is what makes a
// half-gigabyte clip indexable on the box. The fingerprint is taken in the
// same pass, so a clip is still read only once.
func (i *Indexer) hashStream(ctx context.Context, key string) (hash, fp string, size int64, err error) {
	rc, err := i.Store.Get(ctx, key)
	if err != nil {
		return "", "", 0, err
	}
	defer rc.Close()
	h := sha256.New()
	counted := &countWriter{w: h}
	tee := io.TeeReader(rc, counted)
	fp, fpErr := fingerprint.Of(tee, key)
	// Of reads to the end even when it cannot make sense of the file; this
	// only finishes the job if the read itself failed part way.
	if _, err := io.Copy(io.Discard, tee); err != nil {
		return "", "", 0, err
	}
	if fpErr != nil && !errors.Is(fpErr, fingerprint.ErrMalformed) {
		return "", "", 0, fpErr
	}
	return hex.EncodeToString(h.Sum(nil)), fp, counted.n, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// record resolves identity against the catalog and writes the row.
func (i *Indexer) record(ctx context.Context, info storage.ObjectInfo, pa pass, byPath *db.Photo, f facts) (bool, error) {
	key := info.Key
	// Held for the whole of resolve-and-write: two Sources holding the same
	// bytes must not each decide this photo is new to the catalog.
	defer i.lockContent(f.hash)()

	byHash, err := lookupPhoto(i.DB.GetPhotoByHash(ctx, f.hash))
	if err != nil {
		return false, err
	}
	// One library, so the content hash is the key outright: there is no other
	// owner's Photo it could collide with (ADR 0020).
	keepKey, action := ResolveIdentity(key, f.hash, byPath, byHash)

	existing := byPath
	if existing == nil {
		existing = byHash
	}
	ptr := i.storagePtr(info)

	// Whether this key gets to be the photo's Original, or is the same photo
	// reached a second time through an overlapping Source.
	owns := existing == nil || ownsOriginal(key, existing.Storage.Path, pa.reachable)

	if !pa.force && existing != nil && existing.Hash == f.hash && i.Thumb.HasAll(expectedThumbs(key, existing.Thumbs)...) {
		changed := CaptureChanged(*existing, f.capture)
		// The same bytes under another Source's key: the same bytes also
		// carry the same capture time, so there is nothing to write and the
		// row keeps the Original it has.
		if !owns {
			i.Log.Info("skip overlapping source", "key", key, "original", existing.Storage.Path)
			return true, nil
		}
		if action == IdentityRelocate {
			if err := i.touchRelocatedPath(ctx, existing, key, f.hash); err != nil {
				return false, err
			}
		}
		// What fingerprints added: the fingerprint itself, and a clip's
		// location, which the catalog did not read before (ADR 0036).
		learned := existing.Fingerprint != f.fingerprint || (existing.EXIF.GPS == nil && f.exif.GPS != nil)
		if changed || learned || existing.Storage.Path != key || existing.DeletedAt != nil || !unchangedOnDisk(existing, info) {
			applyCapture(existing, f.capture)
			existing.Fingerprint = f.fingerprint
			if existing.EXIF.GPS == nil {
				existing.EXIF.GPS = f.exif.GPS
			}
			existing.Storage = ptr
			existing.SizeBytes = f.size
			existing.Kind = f.kind
			existing.DurationMS = f.durationMS
			existing.DeletedAt = nil
			if err := i.DB.UpdateIndexedPhoto(ctx, existing); err != nil {
				return false, err
			}
			i.Log.Info("refresh capture", "key", key, "id", keepKey, "taken_at_local", f.capture.TakenAtLocal)
			return false, nil
		}
		i.Log.Info("skip existing", "key", key, "hash", f.hash[:12])
		return true, nil
	}

	p := &db.Photo{
		Key:         keepKey,
		Kind:        f.kind,
		DurationMS:  f.durationMS,
		Storage:     ptr,
		Hash:        f.hash,
		Fingerprint: f.fingerprint,
		SizeBytes:   f.size,
		MIME:        f.mime,
		Orientation: f.orientation,
		EXIF:        f.exif,
		ImportedAt:  time.Now().UTC(),
	}
	if len(f.thumbSource) > 0 {
		thumbRes, err := i.Thumb.Generate(keepKey, f.thumbSource, f.orientation, f.sizes)
		if err != nil {
			return false, fmt.Errorf("thumb: %w", err)
		}
		p.Dims = db.Dims{W: thumbRes.Width, H: thumbRes.Height}
		p.Thumbs = db.Thumbs{
			S256:  thumbRes.Paths[256],
			S512:  thumbRes.Paths[512],
			S1024: thumbRes.Paths[1024],
			S2048: thumbRes.Paths[thumb.DisplaySize],
		}
	}
	if existing != nil {
		p.ImportedAt = existing.ImportedAt
		p.Favorite = existing.Favorite
		// Re-read because its thumbs were missing, or because the admin
		// forced it — either way an overlapping Source does not get to take
		// the Original with it.
		if !owns {
			p.Storage = existing.Storage
		}
	}
	applyCapture(p, f.capture)
	if existing != nil {
		if err := i.DB.UpdateIndexedPhoto(ctx, p); err != nil {
			return false, fmt.Errorf("update: %w", err)
		}
	} else if err := i.DB.UpsertPhoto(ctx, p); err != nil {
		return false, fmt.Errorf("upsert: %w", err)
	}
	i.Log.Info("indexed", "key", key, "id", keepKey, "hash", f.hash[:12], "kind", f.kind,
		"taken_at_local", f.capture.TakenAtLocal, "source", f.capture.Source)
	return false, nil
}

// read pulls the whole Original once; hash, EXIF, and thumbs share the bytes
// so network Sources are not downloaded twice.
func (i *Indexer) read(ctx context.Context, key string) ([]byte, error) {
	rc, err := i.Store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (i *Indexer) storagePtr(info storage.ObjectInfo) db.StoragePtr {
	ptr := db.StoragePtr{Backend: i.Store.Backend(), Path: info.Key}
	if !info.ModTime.IsZero() {
		mt := info.ModTime.UTC()
		ptr.ModTime = &mt
	}
	return ptr
}

// unchangedOnDisk is the whole reason a resync is fast: a file whose size and
// mtime still match its row is skipped before a byte of it is read.
//
// The comparison has to happen at the precision the catalog keeps, which is
// microseconds (`nullMicros`), while a filesystem reports nanoseconds. Equal
// on the raw values is therefore false for almost every real file — its mtime
// has a sub-microsecond remainder that does not survive the round trip — and
// that quietly turned every scan into a full re-read and re-hash of the
// library (ADR 0004).
func unchangedOnDisk(p *db.Photo, info storage.ObjectInfo) bool {
	if p.Storage.ModTime == nil || info.ModTime.IsZero() || p.SizeBytes != info.Size {
		return false
	}
	return p.Storage.ModTime.UnixMicro() == info.ModTime.UTC().UnixMicro()
}

func lookupPhoto(p *db.Photo, err error) (*db.Photo, error) {
	if err == nil {
		return p, nil
	}
	if errors.Is(err, db.ErrNotFound) || err.Error() == "not found" {
		return nil, nil
	}
	return nil, err
}

func isMedia(key string) bool { return IsMedia(key) }

// IsMedia reports whether a key is a file this indexer would take.
//
// Exported so the folder picker can say how many photos a directory holds
// using the one list of extensions the indexer actually honours, rather than
// a second copy that drifts (ADR 0020).
//
// HEIC needs a libvips built with the HEIF loader, which the -tags vips
// indexer has and the pure Go one does not (ADR 0025). The list is the same
// in both builds deliberately: a build that accepted a file it could not
// decode would fail per photo instead of once, loudly, at startup.
func IsMedia(key string) bool {
	switch strings.ToLower(path.Ext(key)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic", ".heif":
		return true
	}
	// Video needs ffmpeg, which is the indexer's dependency the way libvips
	// is, and for the same reason: no pure-Go decoder exists (ADR 0029).
	return video.IsVideo(key)
}

// expectedThumbs lists the renditions this photo should have on disk.
//
// HasAll treats an empty path as missing, so the display rendition is only
// expected where one is written. Asking for it unconditionally would make
// every JPEG look incomplete and regenerate its whole ladder on each scan.
func expectedThumbs(key string, t db.Thumbs) []string {
	// A video whose poster frame could not be made — a Source with no local
	// path, or an unreadable clip — is still a row worth keeping. Expecting
	// thumbs it never had would make every scan try again and call the file
	// changed, so what it has is what is expected of it.
	if video.IsVideo(key) {
		if t.S256 == "" {
			return nil
		}
		return []string{t.S256, t.S512, t.S1024}
	}
	rels := []string{t.S256, t.S512, t.S1024}
	if !IsWebSafe(key) {
		rels = append(rels, t.S2048)
	}
	return rels
}

// IsWebSafe reports whether a browser can display the original bytes.
//
// HEIC cannot be shown by Chrome or Firefox, so those photos need a
// JPEG rendition for the viewer to open; /api/original serves that instead of
// the original (ADR 0025). Safari would manage the original, but the library
// is not browser-specific.
func IsWebSafe(key string) bool {
	switch strings.ToLower(path.Ext(key)) {
	case ".heic", ".heif":
		return false
	}
	// A video is never given a JPEG stand-in: the viewer plays the original,
	// and the display rendition exists for stills a browser cannot show.
	return !video.IsVideo(key)
}

// mediaMIME names the stored content type. Go's table has no HEIC entry, so
// without the override these rows would say application/octet-stream and the
// viewer would offer a download rather than an image.
func mediaMIME(key string) string {
	switch strings.ToLower(path.Ext(key)) {
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	}
	if video.IsVideo(key) {
		// Go's table calls .mov video/quicktime but has no .m4v, and the
		// player is handed this verbatim.
		return video.MIME(key)
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(key))); t != "" {
		return t
	}
	return "application/octet-stream"
}
