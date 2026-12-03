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
		{upload.Result{Photo: "p", Duplicate: true}, nil, http.StatusConflict},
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

func TestIsUpload(t *testing.T) {
	if !IsUpload(httptest.NewRequest(http.MethodPut, "/memries/api/upload?name=a", nil)) {
		t.Error("PUT /api/upload is an upload")
	}
	if IsUpload(httptest.NewRequest(http.MethodGet, "/api/upload", nil)) {
		t.Error("GET /api/upload is not")
	}
}
