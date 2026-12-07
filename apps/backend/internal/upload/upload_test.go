package upload

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/memries/memries/internal/config"
	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/index"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/thumb"
)

// The real store and the real indexer, in process: what the child would do,
// without the child.
type fixture struct {
	svc   *Service
	store *db.Store
	root  string
}

type folder struct{ id, root string }

func (f folder) UploadFolder(context.Context) (string, string, error) {
	if f.root == "" {
		return "", "", db.ErrNotFound
	}
	return f.id, f.root, nil
}

// inProcess indexes keys under a one-Source store rooted at the library dir.
type inProcess struct {
	idx   *index.Indexer
	mu    sync.Mutex
	calls [][]string
}

func (p *inProcess) IndexFiles(ctx context.Context, keys []string) error {
	p.mu.Lock()
	p.calls = append(p.calls, keys)
	p.mu.Unlock()
	for _, err := range p.idx.IndexKeys(ctx, keys) {
		if err != nil {
			return err
		}
	}
	return nil
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	store, err := db.Connect(ctx, dbConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	lib := t.TempDir()
	root := filepath.Join(lib, "src1")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	local, err := storage.NewLocal(lib)
	if err != nil {
		t.Fatal(err)
	}
	tg, err := thumb.NewGenerator(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	idx := &index.Indexer{Store: local, DB: store, Thumb: tg, Log: quiet}
	return &fixture{
		svc: &Service{
			Folders:   folder{id: "src1", root: root},
			Catalog:   store,
			Indexer:   &inProcess{idx: idx},
			Log:       quiet,
			FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		},
		store: store,
		root:  root,
	}
}

func jpegBytes(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func request(name string, body []byte, modified time.Time) Request {
	return Request{Owner: "reader", Session: "s1", Name: name, Modified: modified,
		Size: int64(len(body)), Body: bytes.NewReader(body)}
}

func TestUploadFilesByCaptureDayAndIndexes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	modified := time.Date(2026, 5, 4, 15, 30, 0, 0, time.UTC)
	body := jpegBytes(t, color.RGBA{200, 10, 10, 255})

	res, err := f.svc.Upload(ctx, request("../../etc/IMG_1234.jpg", body, modified))
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != "upload/2026/05/04/IMG_1234.jpg" || res.Duplicate {
		t.Fatalf("result %+v", res)
	}
	full := filepath.Join(f.root, "upload", "2026", "05", "04", "IMG_1234.jpg")
	st, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	if !st.ModTime().Equal(modified) {
		t.Fatalf("mtime %s, want the browser's %s", st.ModTime(), modified)
	}
	p, err := f.store.GetPhotoByPath(ctx, "src1/upload/2026/05/04/IMG_1234.jpg")
	if err != nil || p.Key != res.Photo {
		t.Fatalf("not indexed: %+v %v", p, err)
	}
	if !strings.HasPrefix(p.TakenAtLocal, "2026-05-04") {
		t.Fatalf("taken_at_local %q", p.TakenAtLocal)
	}
	// Nothing left half-written.
	left, _ := os.ReadDir(filepath.Join(f.root, "upload", incomingDir))
	if len(left) != 0 {
		t.Fatalf("incoming not empty: %v", left)
	}
	albums, _ := f.store.ListAlbums(ctx, "reader")
	if len(albums) != 1 || albums[0].Name != db.UploadAlbumName || albums[0].PhotoCount != 1 {
		t.Fatalf("albums %+v", albums)
	}
}

func TestSameNameSameDayGetsASuffix(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	day := time.Date(2025, 1, 2, 9, 0, 0, 0, time.UTC)
	if _, err := f.svc.Upload(ctx, request("a.jpg", jpegBytes(t, color.RGBA{10, 200, 10, 255}), day)); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.Upload(ctx, request("a.jpg", jpegBytes(t, color.RGBA{10, 10, 200, 255}), day))
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != "upload/2025/01/02/a-2.jpg" {
		t.Fatalf("path %q", res.Path)
	}
}

func TestDuplicateWritesNothingAndJoinsTheAlbum(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{50, 50, 50, 255})
	day := time.Date(2024, 3, 3, 9, 0, 0, 0, time.UTC)
	first, err := f.svc.Upload(ctx, request("x.jpg", body, day))
	if err != nil {
		t.Fatal(err)
	}
	// A new session, so the Album is emptied and the duplicate must refill it.
	req := request("copy.jpg", body, day)
	req.Session = "s2"
	res, err := f.svc.Upload(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Duplicate || res.Photo != first.Photo {
		t.Fatalf("want duplicate of %s, got %+v", first.Photo, res)
	}
	if _, err := os.Stat(filepath.Join(f.root, "upload", "2024", "03", "03", "copy.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate was written: %v", err)
	}
	albums, _ := f.store.ListAlbums(ctx, "reader")
	if len(albums) != 1 || albums[0].PhotoCount != 1 {
		t.Fatalf("albums %+v", albums)
	}
}

func TestRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{1, 2, 3, 255})
	now := time.Now()

	cases := []struct {
		name string
		req  Request
		want error
	}{
		{"wrong extension", request("notes.txt", []byte("hello"), now), ErrUnsupported},
		{"png named jpg", request("fake.jpg", []byte("\x89PNG\r\n\x1a\nrest"), now), ErrUnsupported},
		{"no session", func() Request { r := request("a.jpg", body, now); r.Session = ""; return r }(), ErrBadRequest},
		{"unknown length", func() Request { r := request("a.jpg", body, now); r.Size = -1; return r }(), ErrLengthRequired},
		{"too large", func() Request { r := request("a.jpg", body, now); r.Size = MaxBytes + 1; return r }(), ErrTooLarge},
		{"short body", func() Request { r := request("a.jpg", body, now); r.Size += 10; return r }(), ErrIncomplete},
		{"only dots", request("...", body, now), ErrBadRequest},
	}
	for _, c := range cases {
		if _, err := f.svc.Upload(ctx, c.req); !errors.Is(err, c.want) {
			t.Errorf("%s: want %v, got %v", c.name, c.want, err)
		}
	}

	f.svc.FreeSpace = func(string) (uint64, error) { return 10, nil }
	if _, err := f.svc.Upload(ctx, request("a.jpg", body, now)); !errors.Is(err, ErrNoSpace) {
		t.Errorf("no space: got %v", err)
	}

	f.svc.Folders = folder{}
	if _, err := f.svc.Upload(ctx, request("a.jpg", body, now)); !errors.Is(err, ErrOff) {
		t.Errorf("off: got %v", err)
	}
	if f.svc.Enabled(ctx) {
		t.Error("enabled with no folder")
	}

	// Nothing a refusal touched was left on disk.
	left, _ := os.ReadDir(filepath.Join(f.root, "upload", incomingDir))
	if len(left) != 0 {
		t.Fatalf("refusals left files behind: %v", left)
	}
}

func TestAFileTheIndexerCannotReadIsRemoved(t *testing.T) {
	f := newFixture(t)
	// Starts like a JPEG and is nothing else.
	body := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 64)...)
	_, err := f.svc.Upload(context.Background(), request("broken.jpg", body, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))
	if !errors.Is(err, ErrNotIndexed) {
		t.Fatalf("want ErrNotIndexed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "upload", "2020", "01", "01", "broken.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unreadable upload left in the library: %v", err)
	}
}

func TestCleanName(t *testing.T) {
	cases := map[string]string{
		"IMG_1.JPG":                       "IMG_1.JPG",
		`C:\Users\me\Pictures\a.jpg`:      "a.jpg",
		"../../x.png":                     "x.png",
		"  .hidden.heic ":                 "hidden.heic",
		"tab\tname.mp4":                   "tabname.mp4",
		strings.Repeat("é", 100) + ".jpg": strings.Repeat("é", 58) + ".jpg",
	}
	for in, want := range cases {
		got, err := CleanName(in)
		if err != nil || got != want {
			t.Errorf("CleanName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestMatchesExtension(t *testing.T) {
	ftyp := []byte("\x00\x00\x00\x18ftypheic")
	ok := map[string][]byte{
		"a.jpg":  {0xFF, 0xD8, 0xFF, 0xE1},
		"a.png":  []byte("\x89PNG\r\n\x1a\n"),
		"a.gif":  []byte("GIF89a"),
		"a.webp": []byte("RIFF\x00\x00\x00\x00WEBP"),
		"a.heic": ftyp,
		"a.mov":  []byte("\x00\x00\x00\x08wide"),
		"a.mp4":  []byte("\x00\x00\x00\x18ftypisom"),
		"a.webm": {0x1A, 0x45, 0xDF, 0xA3},
	}
	for name, head := range ok {
		if !MatchesExtension(name, head) {
			t.Errorf("%s should match", name)
		}
	}
	if MatchesExtension("a.heic", []byte{0xFF, 0xD8, 0xFF}) {
		t.Error("a JPEG named .heic matched")
	}
}

func dbConfig(t *testing.T) *config.Config {
	return &config.Config{Database: config.Database{Driver: db.DriverSQLite, DSN: filepath.Join(t.TempDir(), "catalog.db")}}
}

// cancelling cancels the upload's request as the indexer starts, as a phone
// dropping the connection while a long video indexes does.
type cancelling struct {
	FileIndexer
	cancel context.CancelFunc
}

func (c cancelling) IndexFiles(ctx context.Context, keys []string) error {
	c.cancel()
	return c.FileIndexer.IndexFiles(ctx, keys)
}

func TestADroppedRequestKeepsTheIndexedFile(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.svc.Indexer = cancelling{FileIndexer: f.svc.Indexer, cancel: cancel}
	body := jpegBytes(t, color.RGBA{R: 200, A: 255})
	res, err := f.svc.Upload(ctx, request("late.jpg", body, time.Date(2021, 3, 4, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	p, err := f.store.GetPhoto(context.Background(), "", res.Photo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.root, filepath.FromSlash(res.Path))); err != nil {
		t.Fatalf("photo %s in the catalog, its file gone: %v", p.Key, err)
	}
}

func TestSyncUploadJoinsNoAlbumAndNeedsNoSession(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	day := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	body := jpegBytes(t, color.RGBA{30, 60, 90, 255})

	req := request("sync.jpg", body, day)
	req.Session, req.NoAlbum = "", true
	res, err := f.svc.Upload(ctx, req)
	if err != nil || res.Duplicate {
		t.Fatalf("sync upload: %+v, %v", res, err)
	}
	// The same bytes again: a duplicate, and still no Album.
	again := request("sync.jpg", body, day)
	again.Session, again.NoAlbum = "", true
	if res, err := f.svc.Upload(ctx, again); err != nil || !res.Duplicate {
		t.Fatalf("second sync upload: %+v, %v", res, err)
	}
	if albums, _ := f.store.ListAlbums(ctx, "reader"); len(albums) != 0 {
		t.Fatalf("a sync upload made an album: %+v", albums)
	}
}

func TestKnownAnswersWithTheHashesTheLibraryHolds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{90, 60, 30, 255})
	if _, err := f.svc.Upload(ctx, request("k.jpg", body, time.Now())); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	held := hex.EncodeToString(sum[:])
	absent := strings.Repeat("0", 64)

	got, err := f.svc.Known(ctx, []string{held, absent})
	if err != nil || len(got) != 1 || got[0] != held {
		t.Fatalf("known = %v, %v", got, err)
	}
	for _, bad := range [][]string{{"ABC"}, {strings.ToUpper(held)}, make([]string, MaxKnown+1)} {
		if _, err := f.svc.Known(ctx, bad); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("%d hashes starting %q: want ErrBadRequest, got %v", len(bad), bad[0], err)
		}
	}
}

// gpsJPEG is body with an EXIF block saying where it was taken, as a phone
// writes it. zeroed is the same block as Android hands it to an app without
// the location permission: every GPS byte zero, the length unchanged.
func gpsJPEG(body []byte, zeroed bool) []byte {
	le := binary.LittleEndian
	tiff := make([]byte, 128)
	copy(tiff, "II*\x00")
	le.PutUint32(tiff[4:], 8)
	// IFD0: one entry pointing at the GPS IFD.
	le.PutUint16(tiff[8:], 1)
	le.PutUint16(tiff[10:], 0x8825)
	le.PutUint16(tiff[12:], 4)
	le.PutUint32(tiff[14:], 1)
	le.PutUint32(tiff[18:], 26)
	// GPS IFD at 26: four entries, then the two rationals at 80 and 104.
	gps := tiff[26:]
	le.PutUint16(gps, 4)
	entry := func(i int, tag, typ uint16, count, value uint32) {
		e := gps[2+12*i:]
		le.PutUint16(e, tag)
		le.PutUint16(e[2:], typ)
		le.PutUint32(e[4:], count)
		le.PutUint32(e[8:], value)
	}
	entry(0, 1, 2, 2, uint32('N'))
	entry(1, 2, 5, 3, 80)
	entry(2, 3, 2, 2, uint32('E'))
	entry(3, 4, 5, 3, 104)
	for i, v := range []uint32{51, 1, 3, 1, 1548, 100, 3, 1, 44, 1, 1464, 100} {
		le.PutUint32(tiff[80+4*i:], v)
	}
	if zeroed {
		clear(tiff[80:128])
		for i := 0; i < 4; i += 2 { // the N and E references
			clear(gps[2+12*i+8 : 2+12*i+12])
		}
	}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, body[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, body[2:]...)
}

// The same photo twice: once through a browser on the phone, which gets the
// copy with the location zeroed, then from the sync app, which gets the
// original. The original takes the copy's place (ADR 0036).
func TestAnUploadWithItsLocationReplacesTheCopyWithout(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var retired []string
	f.svc.Retire = func(_ context.Context, key string) error {
		retired = append(retired, key)
		return nil
	}
	body := jpegBytes(t, color.RGBA{90, 30, 30, 255})
	original, redacted := gpsJPEG(body, false), gpsJPEG(body, true)
	day := time.Date(2026, 10, 25, 14, 26, 0, 0, time.UTC)

	poor, err := f.svc.Upload(ctx, request("32945.jpg", redacted, day))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.CreateAlbumWithPhotos(ctx, "reader", "trip", []string{poor.Photo}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.SetFavorite(ctx, "reader", poor.Photo, true); err != nil {
		t.Fatal(err)
	}

	sync := request("PXL_20261025_142610572.jpg", original, day)
	sync.NoAlbum = true
	rich, err := f.svc.Upload(ctx, sync)
	if err != nil {
		t.Fatal(err)
	}
	if rich.Duplicate || rich.Photo == poor.Photo {
		t.Fatalf("the original was taken for a duplicate: %+v", rich)
	}
	if len(retired) != 1 || retired[0] != poor.Photo {
		t.Fatalf("retired %v, want [%s]", retired, poor.Photo)
	}
	p, err := f.store.GetPhoto(ctx, "reader", rich.Photo)
	if err != nil {
		t.Fatal(err)
	}
	if p.EXIF.GPS == nil || !p.Favorite {
		t.Fatalf("the original: gps %v, favorite %v", p.EXIF.GPS, p.Favorite)
	}
	albums, _ := f.store.ListAlbums(ctx, "reader")
	for _, a := range albums {
		if a.Name == "trip" && (len(a.PhotoIDs) != 1 || a.PhotoIDs[0] != rich.Photo) {
			t.Fatalf("trip holds %v, want [%s]", a.PhotoIDs, rich.Photo)
		}
	}
}

// The other order: the library already has the original, so the copy
// without a location is a duplicate and is not written.
func TestACopyWithoutItsLocationIsADuplicateOfTheOriginal(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.svc.Retire = func(context.Context, string) error {
		t.Fatal("nothing should be retired")
		return nil
	}
	body := jpegBytes(t, color.RGBA{30, 90, 30, 255})
	day := time.Date(2026, 10, 25, 14, 26, 0, 0, time.UTC)
	first, err := f.svc.Upload(ctx, request("PXL.jpg", gpsJPEG(body, false), day))
	if err != nil {
		t.Fatal(err)
	}
	req := request("32945.jpg", gpsJPEG(body, true), day)
	req.Session = "s2"
	res, err := f.svc.Upload(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Duplicate || res.Photo != first.Photo {
		t.Fatalf("want a duplicate of %s, got %+v", first.Photo, res)
	}
	if _, err := os.Stat(filepath.Join(f.root, "upload", "2026", "10", "25", "32945.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the copy was written: %v", err)
	}
	// Two copies that both lack a location: the library's stands too.
	again := request("other.jpg", gpsJPEG(body, true), day)
	again.Session = "s3"
	if res, err := f.svc.Upload(ctx, again); err != nil || !res.Duplicate || res.Photo != first.Photo {
		t.Fatalf("want a duplicate of %s, got %+v, %v", first.Photo, res, err)
	}
}
