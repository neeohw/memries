package index

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/thumb"
)

type memPhotos struct {
	mu    sync.Mutex
	byKey map[string]*db.Photo
}

// clone also truncates the stored mtime to microseconds, because that is what
// the SQL store does (`nullMicros`) and a double that keeps more precision
// than the real thing hides exactly one bug: the cheap "unchanged on disk"
// check comparing a nanosecond mtime against a microsecond one.
func (m *memPhotos) clone(p *db.Photo) *db.Photo {
	cp := *p
	if cp.Storage.ModTime != nil {
		t := time.UnixMicro(cp.Storage.ModTime.UTC().UnixMicro()).UTC()
		cp.Storage.ModTime = &t
	}
	return &cp
}

func (m *memPhotos) GetPhoto(_ context.Context, _, key string) (*db.Photo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.byKey[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return m.clone(p), nil
}

func (m *memPhotos) GetPhotoByHash(_ context.Context, hash string) (*db.Photo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.byKey {
		if p.Hash == hash {
			return m.clone(p), nil
		}
	}
	return nil, db.ErrNotFound
}

func (m *memPhotos) GetPhotoByPath(_ context.Context, path string) (*db.Photo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.byKey {
		if p.Storage.Path == path {
			return m.clone(p), nil
		}
	}
	return nil, db.ErrNotFound
}

func (m *memPhotos) UpsertPhoto(_ context.Context, p *db.Photo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byKey == nil {
		m.byKey = map[string]*db.Photo{}
	}
	m.byKey[p.Key] = m.clone(p)
	return nil
}

func (m *memPhotos) UpdateIndexedPhoto(_ context.Context, p *db.Photo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.byKey[p.Key]
	if !ok {
		return db.ErrNotFound
	}
	favorite := existing.Favorite
	next := m.clone(p)
	next.Favorite = favorite
	m.byKey[p.Key] = next
	return nil
}

func (m *memPhotos) ListPhotoStorage(_ context.Context) ([]db.PhotoStorageRef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []db.PhotoStorageRef
	for _, p := range m.byKey {
		out = append(out, db.PhotoStorageRef{Key: p.Key, Path: p.Storage.Path})
	}
	return out, nil
}

func (m *memPhotos) SoftDeletePhoto(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.byKey[key]; ok {
		now := time.Now().UTC()
		p.DeletedAt = &now
	}
	return nil
}

func writeJPEG(t *testing.T, path string, r, g, b uint8) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, image.NewRGBA(image.Rect(0, 0, 1, 1)).At(0, 0))
			img.Pix[(y*img.Stride)+x*4+0] = r
			img.Pix[(y*img.Stride)+x*4+1] = g
			img.Pix[(y*img.Stride)+x*4+2] = b
			img.Pix[(y*img.Stride)+x*4+3] = 255
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func newTestIndexer(t *testing.T, root string, repo *memPhotos) *Indexer {
	t.Helper()
	store, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	tg, err := thumb.NewGenerator(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Indexer{Store: store, DB: repo, Thumb: tg, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
}

func TestIndexUsesFileTimeWhenExifMissing(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/plain.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 200, 10, 10)
	mtime := time.Date(2022, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos %d", len(repo.byKey))
	}
	for _, p := range repo.byKey {
		if p.TakenAtSource != SourceBirth && p.TakenAtSource != SourceMtime {
			t.Fatalf("source %q", p.TakenAtSource)
		}
		if p.TakenAtLocal[:10] != "2022-06-01" && p.TakenAtSource == SourceMtime {
			t.Fatalf("local %q source %q", p.TakenAtLocal, p.TakenAtSource)
		}
	}
}

func TestResyncKeepsIdentityAndFavoriteWhenContentChanges(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/keep.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 10, 200, 10)
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos %d", len(repo.byKey))
	}
	var id, oldHash string
	for _, p := range repo.byKey {
		id = p.Key
		oldHash = p.Hash
		p.Favorite = true
	}
	writeJPEG(t, full, 10, 10, 200)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("after resync photos %d", len(repo.byKey))
	}
	got := repo.byKey[id]
	if got == nil {
		t.Fatal("identity lost")
	}
	if !got.Favorite {
		t.Fatal("favorite lost")
	}
	if got.Hash == oldHash {
		t.Fatal("expected new hash")
	}
}

func TestRestoredOriginalClearsSoftDelete(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/restore.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 10, 200, 10)
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos %d", len(repo.byKey))
	}
	var id string
	for _, p := range repo.byKey {
		id = p.Key
	}

	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}

	writeJPEG(t, full, 10, 200, 10)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	got := repo.byKey[id]
	if got == nil {
		t.Fatal("identity lost")
	}
	if got.DeletedAt != nil {
		t.Fatal("expected DeletedAt cleared after same-path restore")
	}
}

// failingPrefix walks like its inner store except for one prefix, which is
// unreachable (e.g. a sleeping NAS).
type failingPrefix struct {
	storage.Storage
	down string
}

func (f failingPrefix) Walk(ctx context.Context, prefix string, fn func(storage.ObjectInfo) error) error {
	if prefix == f.down {
		return errors.New("dial tcp: connection refused")
	}
	return f.Storage.Walk(ctx, prefix, fn)
}

func (f failingPrefix) Stat(ctx context.Context, key string) (storage.ObjectInfo, error) {
	if strings.HasPrefix(key, f.down+"/") {
		return storage.ObjectInfo{}, errors.New("dial tcp: connection refused")
	}
	return f.Storage.Stat(ctx, key)
}

func TestUnreachablePrefixFailsSoftAndKeepsItsPhotos(t *testing.T) {
	root := t.TempDir()
	writeJPEG(t, filepath.Join(root, "nas", "a.jpg"), 10, 200, 10)
	writeJPEG(t, filepath.Join(root, "disk", "b.jpg"), 200, 10, 10)
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	opts := Options{Prefixes: []string{"nas", "disk"}}
	if _, err := idx.Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 2 {
		t.Fatalf("photos %d", len(repo.byKey))
	}

	idx.Store = failingPrefix{Storage: idx.Store, down: "nas"}
	res, err := idx.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("one reachable source should not fail the run: %v", err)
	}
	if res.Failed != 1 || res.Discovered != 1 {
		t.Fatalf("result = %+v", res)
	}
	for _, p := range repo.byKey {
		if p.DeletedAt != nil {
			t.Fatalf("pruned %s while its source was unreachable", p.Storage.Path)
		}
	}
}

// A resync must not re-read the library. The cheap check is size plus mtime,
// so the second run here should stat one file and stop — and the mtime carries
// nanoseconds, as every file on a real disk does, because that remainder is
// what the catalog drops and what the comparison used to trip over (ADR 0004).
func TestSecondRunSkipsWhatDidNotChange(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/holiday.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 200, 10, 10)
	mtime := time.Unix(1700000000, 123456789)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}

	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	opts := Options{Prefixes: []string{"admin@example.com"}}

	first, err := idx.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Indexed != 1 {
		t.Fatalf("first run indexed %d, want 1", first.Indexed)
	}

	second, err := idx.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Skipped != 1 || second.Indexed != 0 {
		t.Errorf("second run indexed %d and skipped %d, want 0 and 1 — the file was read again",
			second.Indexed, second.Skipped)
	}
}

// --force is the way past the cheap check, for a file edited in place without
// its size or mtime moving, and for repairing a thumb that is wrong rather
// than missing.
func TestForceReindexesEvenWhenNothingChanged(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/holiday.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 200, 10, 10)
	mtime := time.Unix(1700000000, 123456789)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}

	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"admin@example.com"}}); err != nil {
		t.Fatal(err)
	}
	forced, err := idx.Run(context.Background(), Options{
		Prefixes: []string{"admin@example.com"},
		Force:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if forced.Skipped != 0 {
		t.Errorf("forced run skipped %d, want 0", forced.Skipped)
	}
}

// A Source added above one already connected sees the same files through a
// second key: the catalog keys a photo as `<source id>/<path inside it>`, so
// `/data/photos` and `/data/photos/2019` reach one file under two names.
//
// Identity is the content hash, not the path (ADR 0005), so the photo is
// adopted rather than added again — and the parent takes the Original, which
// is what keeps the photo in the library once the child is disconnected.
func TestParentSourceAdoptsAPhotoInsteadOfIndexingItTwice(t *testing.T) {
	root, idx, repo := overlappingSources(t)

	// The child alone first: the state before the parent folder is added.
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"child"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos after the child source = %d, want 1", len(repo.byKey))
	}
	var id string
	for _, p := range repo.byKey {
		id = p.Key
		if p.Storage.Path != "child/a.jpg" {
			t.Fatalf("Original = %q, want child/a.jpg", p.Storage.Path)
		}
	}

	// Now the parent is connected too and both are walked.
	res, err := idx.Run(context.Background(), Options{Prefixes: []string{"child", "parent"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos after the parent source = %d, want 1: the same bytes are one photo, whichever Source reaches them", len(repo.byKey))
	}
	if res.Indexed != 0 {
		t.Errorf("Indexed = %d, want 0: nothing here is new to the catalog", res.Indexed)
	}
	p := repo.byKey[id]
	if p == nil {
		t.Fatalf("the photo lost its identity; keys = %v", keysOf(repo))
	}
	if p.Storage.Path != "parent/2019/a.jpg" {
		t.Errorf("Original = %q, want parent/2019/a.jpg: the outer Source holds it", p.Storage.Path)
	}
	if p.DeletedAt != nil {
		t.Error("the photo was pruned while both Sources could still see it")
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p.Storage.Path))); err != nil {
		t.Errorf("Original %q does not resolve: %v", p.Storage.Path, err)
	}
}

// And it stays there. Two overlapping Sources used to hand the row back and
// forth, rewriting it on every scan, because nothing decided between them.
func TestOverlappingSourcesSettleOnTheOuterOriginal(t *testing.T) {
	_, idx, repo := overlappingSources(t)
	opts := Options{Prefixes: []string{"child", "parent"}}

	for run := 0; run < 4; run++ {
		if _, err := idx.Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		if len(repo.byKey) != 1 {
			t.Fatalf("run %d: photos = %d, want 1", run, len(repo.byKey))
		}
		for _, p := range repo.byKey {
			if p.Storage.Path != "parent/2019/a.jpg" {
				t.Fatalf("run %d: Original = %q, want parent/2019/a.jpg", run, p.Storage.Path)
			}
		}
	}

	// Walking them the other way round is the same answer: the rule is the
	// Sources' shape, not the order a run happens to reach them in.
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"parent", "child"}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range repo.byKey {
		if p.Storage.Path != "parent/2019/a.jpg" {
			t.Errorf("walked parent first: Original = %q, want parent/2019/a.jpg", p.Storage.Path)
		}
	}
}

// Disconnecting the Source that holds the Original must not take the photo
// with it: the remaining Source adopts it instead of the prune pass deleting
// a photo that is still there.
func TestTheRemainingSourceAdoptsAPhotoWhenTheOwnerIsDisconnected(t *testing.T) {
	_, idx, repo := overlappingSources(t)
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"child", "parent"}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range repo.byKey {
		if p.Storage.Path != "parent/2019/a.jpg" {
			t.Fatalf("Original = %q, want the parent to hold it first", p.Storage.Path)
		}
	}

	// The parent is disconnected, so only the child is walked.
	if _, err := idx.Run(context.Background(), Options{Prefixes: []string{"child"}}); err != nil {
		t.Fatal(err)
	}
	if len(repo.byKey) != 1 {
		t.Fatalf("photos = %d, want 1", len(repo.byKey))
	}
	for _, p := range repo.byKey {
		if p.Storage.Path != "child/a.jpg" {
			t.Errorf("Original = %q, want child/a.jpg: the child still holds this photo", p.Storage.Path)
		}
		if p.DeletedAt != nil {
			t.Error("the photo was deleted although the child Source still holds it")
		}
	}
}

// An unreachable Source is not an absent one. A sleeping NAS must not hand
// its photos to whatever else can see them, or waking it up would move them
// all back again.
func TestAnUnreachableOwnerKeepsItsOriginal(t *testing.T) {
	_, idx, repo := overlappingSources(t)
	opts := Options{Prefixes: []string{"child", "parent"}}
	if _, err := idx.Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}

	idx.Store = failingPrefix{Storage: idx.Store, down: "parent"}
	if _, err := idx.Run(context.Background(), opts); err != nil {
		t.Fatalf("one reachable source should not fail the run: %v", err)
	}
	for _, p := range repo.byKey {
		if p.Storage.Path != "parent/2019/a.jpg" {
			t.Errorf("Original = %q, want parent/2019/a.jpg kept while its Source is only unreachable", p.Storage.Path)
		}
		if p.DeletedAt != nil {
			t.Error("pruned while its Source was unreachable")
		}
	}
}

// overlappingSources is one photo on disk that two Sources both see: a child
// Source holding it directly and a parent Source holding the folder it is in.
func overlappingSources(t *testing.T) (string, *Indexer, *memPhotos) {
	t.Helper()
	root := t.TempDir()
	child := filepath.Join(root, "child", "a.jpg")
	writeJPEG(t, child, 10, 200, 10)
	parent := filepath.Join(root, "parent", "2019", "a.jpg")
	if err := os.MkdirAll(filepath.Dir(parent), 0o755); err != nil {
		t.Fatal(err)
	}
	// A hard link, so both names are the same inode and the same bytes.
	if err := os.Link(child, parent); err != nil {
		t.Fatal(err)
	}
	repo := &memPhotos{}
	return root, newTestIndexer(t, root, repo), repo
}

func keysOf(repo *memPhotos) []string {
	out := make([]string, 0, len(repo.byKey))
	for k := range repo.byKey {
		out = append(out, k)
	}
	return out
}

func TestIndexKeysIndexesOnlyThoseFilesAndPrunesNothing(t *testing.T) {
	root := t.TempDir()
	writeJPEG(t, filepath.Join(root, "src", "old.jpg"), 200, 10, 10)
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	ctx := context.Background()
	if _, err := idx.Run(ctx, Options{Prefixes: []string{"src"}}); err != nil {
		t.Fatal(err)
	}

	// A new file appears, and an indexed one is not part of the request:
	// IndexKeys must neither walk to the second nor prune the first.
	writeJPEG(t, filepath.Join(root, "src", "upload", "2026", "05", "04", "new.jpg"), 10, 200, 10)
	writeJPEG(t, filepath.Join(root, "src", "stray.jpg"), 10, 10, 200)
	errs := idx.IndexKeys(ctx, []string{"src/upload/2026/05/04/new.jpg", "src/missing.jpg", "src/notes.txt"})
	if errs[0] != nil {
		t.Fatalf("new file: %v", errs[0])
	}
	if errs[1] == nil || errs[2] == nil {
		t.Fatalf("missing and non-media keys must fail on their own: %v", errs)
	}
	if _, err := repo.GetPhotoByPath(ctx, "src/upload/2026/05/04/new.jpg"); err != nil {
		t.Fatalf("new file not indexed: %v", err)
	}
	if _, err := repo.GetPhotoByPath(ctx, "src/stray.jpg"); err == nil {
		t.Fatal("IndexKeys walked to a file it was not given")
	}
	if p, err := repo.GetPhotoByPath(ctx, "src/old.jpg"); err != nil || p.DeletedAt != nil {
		t.Fatalf("IndexKeys pruned a file it was not given: %+v %v", p, err)
	}
}

// A catalog from before fingerprints learns them on the next scan: the one
// row a scan would otherwise skip is read once more, and then skipped again
// (ADR 0036).
func TestAScanFillsInAMissingFingerprintOnce(t *testing.T) {
	root := t.TempDir()
	key := "admin@example.com/holiday.jpg"
	full := filepath.Join(root, filepath.FromSlash(key))
	writeJPEG(t, full, 200, 10, 10)
	mtime := time.Unix(1700000000, 0)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	repo := &memPhotos{}
	idx := newTestIndexer(t, root, repo)
	opts := Options{Prefixes: []string{"admin@example.com"}}
	if _, err := idx.Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	p, _ := repo.GetPhotoByPath(context.Background(), key)
	if p == nil || p.Fingerprint == "" {
		t.Fatalf("a new JPEG has no fingerprint: %+v", p)
	}
	want := p.Fingerprint

	// As an older catalog has it.
	p.Fingerprint = ""
	if err := repo.UpdateIndexedPhoto(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	second, err := idx.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Skipped != 0 {
		t.Fatalf("second run skipped %d, want the row read again", second.Skipped)
	}
	if p, _ := repo.GetPhotoByPath(context.Background(), key); p.Fingerprint != want {
		t.Fatalf("fingerprint %q after the rescan, want %q", p.Fingerprint, want)
	}
	third, err := idx.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if third.Skipped != 1 {
		t.Fatalf("third run skipped %d, want 1", third.Skipped)
	}
}
