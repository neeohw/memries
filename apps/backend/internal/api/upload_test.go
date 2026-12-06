package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/memries/memries/internal/upload"
)

type fakeUploader struct {
	enabled bool
	got     upload.Request
	body    string
	res     upload.Result
	err     error

	// The resumable path.
	pending   upload.Pending
	appended  *upload.Result
	offset, n int64
	owner, id string
	cancelled bool

	known, asked []string
}

func (f *fakeUploader) Known(_ context.Context, hashes []string) ([]string, error) {
	f.asked = hashes
	return f.known, f.err
}

func (f *fakeUploader) Begin(_ context.Context, req upload.Request) (upload.Pending, error) {
	f.got = req
	return f.pending, f.err
}

func (f *fakeUploader) Status(_ context.Context, owner, id string) (upload.Pending, error) {
	f.owner, f.id = owner, id
	return f.pending, f.err
}

func (f *fakeUploader) Append(_ context.Context, owner, id string, offset int64, body io.Reader, n int64) (upload.Pending, *upload.Result, error) {
	f.owner, f.id, f.offset, f.n = owner, id, offset, n
	b, _ := io.ReadAll(body)
	f.body = string(b)
	return f.pending, f.appended, f.err
}

func (f *fakeUploader) Cancel(_ context.Context, owner, id string) error {
	f.owner, f.id, f.cancelled = owner, id, true
	return f.err
}

func (f *fakeUploader) Enabled(context.Context) bool { return f.enabled }

func (f *fakeUploader) Upload(_ context.Context, req upload.Request) (upload.Result, error) {
	f.got = req
	b, _ := io.ReadAll(req.Body)
	f.body = string(b)
	return f.res, f.err
}

func uploadRouter(a *API) http.Handler {
	r := chi.NewRouter()
	a.Routes(r)
	return r
}

func TestUploadPassesTheFileThrough(t *testing.T) {
	up := &fakeUploader{enabled: true, res: upload.Result{Photo: "p1", Path: "upload/2026/05/04/a.jpg"}}
	h := uploadRouter(&API{Uploads: up})

	req := httptest.NewRequest(http.MethodPut, "/upload?name=a.jpg&modified=1714831800000&session=s1", strings.NewReader("bytes"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, withUser(req, "reader"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if up.got.Owner != "reader" || up.got.Session != "s1" || up.got.Name != "a.jpg" ||
		up.got.Size != 5 || up.body != "bytes" || !up.got.Modified.Equal(time.UnixMilli(1714831800000)) {
		t.Fatalf("request %+v body %q", up.got, up.body)
	}
	var res upload.Result
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil || res.Photo != "p1" {
		t.Fatalf("body %+v %v", res, err)
	}
}

func TestUploadTakesItsSizeFromTheQueryWhenAProxyDroppedTheLength(t *testing.T) {
	up := &fakeUploader{enabled: true, res: upload.Result{Photo: "p1"}}
	h := uploadRouter(&API{Uploads: up})
	req := httptest.NewRequest(http.MethodPut, "/upload?name=a.jpg&size=5&session=s1", strings.NewReader("bytes"))
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, withUser(req, "reader"))
	if rec.Code != http.StatusCreated || up.got.Size != 5 {
		t.Fatalf("status %d, size %d", rec.Code, up.got.Size)
	}
}

func TestUploadStatuses(t *testing.T) {
	cases := []struct {
		res  upload.Result
		err  error
		want int
	}{
		{upload.Result{Photo: "p", Duplicate: true}, nil, http.StatusOK},
		{upload.Result{}, upload.ErrOff, http.StatusServiceUnavailable},
		{upload.Result{}, upload.ErrUnsupported, http.StatusUnsupportedMediaType},
		{upload.Result{}, upload.ErrTooLarge, http.StatusRequestEntityTooLarge},
		{upload.Result{}, upload.ErrNoSpace, http.StatusInsufficientStorage},
		{upload.Result{}, upload.ErrNotIndexed, http.StatusUnprocessableEntity},
		{upload.Result{}, upload.ErrLengthRequired, http.StatusLengthRequired},
		{upload.Result{}, errors.New("disk on fire"), http.StatusInternalServerError},
	}
	for _, c := range cases {
		h := uploadRouter(&API{Uploads: &fakeUploader{res: c.res, err: c.err}})
		req := httptest.NewRequest(http.MethodPut, "/upload?name=a.jpg&session=s", strings.NewReader("x"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, withUser(req, "reader"))
		if rec.Code != c.want {
			t.Errorf("%v: status %d, want %d", c.err, rec.Code, c.want)
		}
	}
}

func TestUploadStatusSaysWhetherUploadIsOn(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		h := uploadRouter(&API{Uploads: &fakeUploader{enabled: enabled}})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, withUser(httptest.NewRequest(http.MethodGet, "/upload", nil), "reader"))
		var body struct {
			Enabled bool `json:"enabled"`
		}
		_ = json.NewDecoder(rec.Body).Decode(&body)
		if rec.Code != http.StatusOK || body.Enabled != enabled {
			t.Fatalf("enabled=%v: status %d body %+v", enabled, rec.Code, body)
		}
	}
	// No identity, no answer.
	h := uploadRouter(&API{Uploads: &fakeUploader{enabled: true}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/upload?name=a.jpg", strings.NewReader("x")))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous upload: status %d", rec.Code)
	}
}

func TestResumableRoutes(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	serve := func(up *fakeUploader, method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		uploadRouter(&API{Uploads: up}).ServeHTTP(rec, withUser(req, "reader"))
		return rec
	}

	up := &fakeUploader{pending: upload.Pending{ID: id, Size: 10}}
	rec := serve(up, http.MethodPost, "/uploads", `{"name":"a.jpg","size":10,"modified":1714831800000,"session":"s1"}`)
	if rec.Code != http.StatusCreated || up.got.Name != "a.jpg" || up.got.Size != 10 || up.got.Owner != "reader" ||
		!up.got.Modified.Equal(time.UnixMilli(1714831800000)) || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("begin: %d %s %+v", rec.Code, rec.Body, up.got)
	}

	if up.got.NoAlbum {
		t.Fatal("a browser upload, with no album flag, was taken for a sync")
	}
	up = &fakeUploader{pending: upload.Pending{ID: id, Size: 10}}
	rec = serve(up, http.MethodPost, "/uploads", `{"name":"a.jpg","size":10,"album":false}`)
	if rec.Code != http.StatusCreated || !up.got.NoAlbum {
		t.Fatalf("sync begin: %d %s %+v", rec.Code, rec.Body, up.got)
	}

	up = &fakeUploader{pending: upload.Pending{ID: id, Offset: 4, Size: 10}}
	if rec := serve(up, http.MethodGet, "/uploads/"+id, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"offset":4`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	// A chunk in the middle: 200 and the new offset.
	up = &fakeUploader{pending: upload.Pending{ID: id, Offset: 7, Size: 10}}
	rec = serve(up, http.MethodPatch, "/uploads/"+id+"?offset=4", "abc")
	if rec.Code != http.StatusOK || up.offset != 4 || up.n != 3 || up.body != "abc" || up.id != id || up.owner != "reader" {
		t.Fatalf("append: %d %+v", rec.Code, up)
	}

	// The last chunk: the finished file's answer.
	up = &fakeUploader{appended: &upload.Result{Photo: "p1", Path: "upload/2026/05/04/a.jpg"}}
	if rec := serve(up, http.MethodPatch, "/uploads/"+id+"?offset=7", "xyz"); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "p1") {
		t.Fatalf("finish: %d %s", rec.Code, rec.Body)
	}

	// The wrong offset: 409 and where to carry on from.
	up = &fakeUploader{pending: upload.Pending{ID: id, Offset: 7, Size: 10}, err: &upload.OffsetError{Offset: 7}}
	if rec := serve(up, http.MethodPatch, "/uploads/"+id+"?offset=0", "x"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"offset":7`) {
		t.Fatalf("offset conflict: %d %s", rec.Code, rec.Body)
	}

	// No offset at all is a client bug, not a resume.
	if rec := serve(&fakeUploader{}, http.MethodPatch, "/uploads/"+id, "x"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing offset: %d", rec.Code)
	}

	// A proxy that dropped the length: the query carries it.
	up = &fakeUploader{pending: upload.Pending{ID: id, Offset: 3, Size: 10}}
	req := httptest.NewRequest(http.MethodPatch, "/uploads/"+id+"?offset=0&length=3", strings.NewReader("abc"))
	req.ContentLength = -1
	rec = httptest.NewRecorder()
	uploadRouter(&API{Uploads: up}).ServeHTTP(rec, withUser(req, "reader"))
	if rec.Code != http.StatusOK || up.n != 3 {
		t.Fatalf("chunked append: %d n=%d", rec.Code, up.n)
	}

	if rec := serve(&fakeUploader{err: upload.ErrNoUpload}, http.MethodGet, "/uploads/"+id, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown upload: %d", rec.Code)
	}
	up = &fakeUploader{}
	if rec := serve(up, http.MethodDelete, "/uploads/"+id, ""); rec.Code != http.StatusNoContent || !up.cancelled {
		t.Fatalf("cancel: %d", rec.Code)
	}
}

func TestIsUpload(t *testing.T) {
	if !IsUpload(httptest.NewRequest(http.MethodPut, "/memries/api/upload?name=a", nil)) {
		t.Error("PUT /api/upload is an upload")
	}
	if !IsUpload(httptest.NewRequest(http.MethodPatch, "/api/uploads/abc?offset=0", nil)) {
		t.Error("a chunk is an upload")
	}
	if IsUpload(httptest.NewRequest(http.MethodPost, "/api/uploads", nil)) {
		t.Error("beginning one is quick")
	}
	if IsUpload(httptest.NewRequest(http.MethodGet, "/api/upload", nil)) {
		t.Error("GET /api/upload is not")
	}
}

func TestKnownUploads(t *testing.T) {
	up := &fakeUploader{known: []string{"aa"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/uploads/known", strings.NewReader(`{"hashes":["aa","bb"]}`))
	uploadRouter(&API{Uploads: up}).ServeHTTP(rec, withUser(req, "reader"))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"known":["aa"]}` ||
		len(up.asked) != 2 {
		t.Fatalf("known: %d %s, asked %v", rec.Code, rec.Body, up.asked)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/uploads/known", strings.NewReader(`{"hashes":["x"]}`))
	uploadRouter(&API{Uploads: &fakeUploader{err: upload.ErrBadRequest}}).ServeHTTP(rec, withUser(req, "reader"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad hash: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/uploads/known", strings.NewReader(`{"hashes":[]}`))
	uploadRouter(&API{}).ServeHTTP(rec, withUser(req, "reader"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("uploads off: %d", rec.Code)
	}
}
