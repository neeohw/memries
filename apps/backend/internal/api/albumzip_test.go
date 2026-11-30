package api

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/storage"
)

func TestZipEntryNamesTakesTheFilename(t *testing.T) {
	got := zipEntryNames([]string{"src1/2026/08/beach.jpg", "src1/holiday/boat.mp4"})
	want := []string{"beach.jpg", "boat.mp4"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// Two Sources can hold the same filename, and an Album is where they meet.
// Without this the archive holds two entries called IMG_1234.jpg and an
// extractor keeps whichever it unpacked last.
func TestZipEntryNamesDisambiguatesCollisions(t *testing.T) {
	got := zipEntryNames([]string{
		"a/IMG_1234.jpg",
		"b/IMG_1234.jpg",
		"c/IMG_1234.jpg",
		"d/no-extension",
		"e/no-extension",
	})
	want := []string{
		"IMG_1234.jpg",
		"IMG_1234 (2).jpg",
		"IMG_1234 (3).jpg",
		"no-extension",
		"no-extension (2)",
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// Windows and macOS match filenames without regard to case, so these two
// would collide on extraction even though the ZIP may hold both.
func TestZipEntryNamesFoldsCaseWhenComparing(t *testing.T) {
	got := zipEntryNames([]string{"a/Photo.JPG", "b/photo.jpg"})
	if got[1] == got[0] || !strings.Contains(got[1], "(2)") {
		t.Fatalf("second entry = %q, want it disambiguated from %q", got[1], got[0])
	}
}

func TestSafeEntryNameStripsWhatExtractorsRefuse(t *testing.T) {
	cases := map[string]string{
		`share\win\holiday.jpg`: "holiday.jpg", // a Windows share's separator
		`a/qu"ote?.jpg`:         "qu_ote_.jpg", // reserved on Windows
		"a/trailing.  ":         "trailing",    // Windows drops trailing dots and spaces
		"a/.hidden.jpg":         "hidden.jpg",  // a leading dot hides the file
		"a/":                    "photo",       // nothing left to use
		"a/ok name.jpg":         "ok name.jpg", // spaces inside are fine
	}
	for in, want := range cases {
		if got := safeEntryName(in); got != want {
			t.Errorf("safeEntryName(%q) = %q, want %q", in, got, want)
		}
	}
}

// RFC 6266: the ASCII `filename` for anything old, `filename*` for the name
// the reader actually gave the Album.
func TestContentDispositionCarriesBothSpellings(t *testing.T) {
	got := contentDisposition("Zürich 2026")
	if !strings.Contains(got, `filename="Z_rich 2026.zip"`) {
		t.Errorf("missing an ASCII fallback: %s", got)
	}
	if !strings.Contains(got, "filename*=UTF-8''Z%C3%BCrich%202026.zip") {
		t.Errorf("missing the encoded name: %s", got)
	}
}

func TestContentDispositionNamesAnUnnamedAlbum(t *testing.T) {
	if got := contentDisposition("   "); !strings.Contains(got, `filename="album.zip"`) {
		t.Errorf("got %s", got)
	}
}

// A store that holds a body per key, so a whole Album can be assembled.
type mapStore struct {
	bodies map[string]string
}

func (m *mapStore) Backend() string { return "local" }
func (m *mapStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	body, ok := m.bodies[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(body)), nil
}
func (m *mapStore) Put(context.Context, string, io.Reader) error { return nil }
func (m *mapStore) Stat(context.Context, string) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, nil
}
func (m *mapStore) URL(context.Context, string, time.Duration) (string, error) { return "", nil }
func (m *mapStore) Delete(context.Context, string) error                       { return nil }
func (m *mapStore) Walk(context.Context, string, func(storage.ObjectInfo) error) error {
	return nil
}

func albumAPI(photos []db.Photo, bodies map[string]string, owner string) *API {
	ids := make([]string, len(photos))
	byKey := map[string]*db.Photo{}
	for i := range photos {
		ids[i] = photos[i].Key
		p := photos[i]
		byKey[p.Key] = &p
	}
	return &API{
		DB: &fakeLibrary{
			photos:     byKey,
			albums:     map[string]*db.AlbumView{"al1": {ID: "al1", Name: "Holiday", PhotoIDs: ids}},
			albumOwner: map[string]string{"al1": owner},
		},
		Store: &mapStore{bodies: bodies},
	}
}

func getDownload(a *API, albumID, user string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get("/albums/{id}/download", a.downloadAlbum)
	req := httptest.NewRequest(http.MethodGet, "/albums/"+albumID+"/download", nil)
	req = withUser(req, user)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func readZip(t *testing.T, body []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("not a readable zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		if f.Method != zip.Store {
			t.Errorf("%s is compressed; stored entries are the point on a Pi", f.Name)
		}
		out[f.Name] = string(data)
	}
	return out
}

func TestDownloadAlbumStreamsEveryOriginal(t *testing.T) {
	photos := []db.Photo{
		{Key: "p1", Storage: db.StoragePtr{Path: "s/beach.jpg"}, TakenAt: time.Now()},
		{Key: "p2", Storage: db.StoragePtr{Path: "s/boat.jpg"}, TakenAt: time.Now()},
	}
	a := albumAPI(photos, map[string]string{"s/beach.jpg": "BEACH", "s/boat.jpg": "BOAT"}, "reader")

	w := getDownload(a, "al1", "reader")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("content type %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="Holiday.zip"`) {
		t.Errorf("content disposition %q", cd)
	}
	// Streamed, so the length is not known when the headers go out. A wrong
	// one would truncate the download; see the handler.
	if cl := w.Header().Get("Content-Length"); cl != "" {
		t.Errorf("Content-Length should be absent, got %q", cl)
	}

	got := readZip(t, w.Body.Bytes())
	if got["beach.jpg"] != "BEACH" || got["boat.jpg"] != "BOAT" {
		t.Fatalf("archive = %v", got)
	}
}

// Albums are per-reader (ADR 0020), so somebody else's Album is not
// downloadable by knowing its id.
func TestDownloadAlbumRefusesAnotherReader(t *testing.T) {
	photos := []db.Photo{{Key: "p1", Storage: db.StoragePtr{Path: "s/a.jpg"}}}
	a := albumAPI(photos, map[string]string{"s/a.jpg": "A"}, "owner")
	if w := getDownload(a, "al1", "someone-else"); w.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", w.Code)
	}
}

func TestDownloadAlbumNotFound(t *testing.T) {
	a := albumAPI(nil, nil, "reader")
	if w := getDownload(a, "nope", "reader"); w.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", w.Code)
	}
}

// A file the Source will not give up is left out rather than replaced with a
// thumbnail: a download that silently holds a 1024px JPEG in place of the
// photo cannot be told apart from the real thing.
func TestDownloadAlbumSkipsWhatItCannotRead(t *testing.T) {
	photos := []db.Photo{
		{Key: "p1", Storage: db.StoragePtr{Path: "s/here.jpg"}},
		{Key: "p2", Storage: db.StoragePtr{Path: "s/gone.jpg"}},
	}
	a := albumAPI(photos, map[string]string{"s/here.jpg": "HERE"}, "reader")

	w := getDownload(a, "al1", "reader")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	got := readZip(t, w.Body.Bytes())
	if len(got) != 1 || got["here.jpg"] != "HERE" {
		t.Fatalf("archive = %v, want only the readable one", got)
	}
}

// The headers wait for the first file to open, which is what leaves a status
// to send when a sleeping NAS means none of them will.
func TestDownloadAlbumFailsWhenNothingOpens(t *testing.T) {
	photos := []db.Photo{{Key: "p1", Storage: db.StoragePtr{Path: "s/gone.jpg"}}}
	a := albumAPI(photos, map[string]string{}, "reader")

	w := getDownload(a, "al1", "reader")
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status %d, want 502", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); strings.Contains(ct, "zip") {
		t.Errorf("sent zip headers for an empty archive: %q", ct)
	}
}

func TestDownloadEmptyAlbum(t *testing.T) {
	a := albumAPI(nil, nil, "reader")
	a.DB.(*fakeLibrary).albums["al1"] = &db.AlbumView{ID: "al1", Name: "Empty"}
	a.DB.(*fakeLibrary).albumOwner["al1"] = "reader"
	if w := getDownload(a, "al1", "reader"); w.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", w.Code)
	}
}
