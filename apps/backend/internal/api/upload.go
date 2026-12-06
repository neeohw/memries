package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/memries/memries/internal/auth"
	"github.com/memries/memries/internal/upload"
)

// Uploader places a reader's file in the library (ADR 0033).
type Uploader interface {
	Enabled(ctx context.Context) bool
	Upload(ctx context.Context, req upload.Request) (upload.Result, error)
	// The resumable path: begin once, append chunks, ask how far it got.
	Begin(ctx context.Context, req upload.Request) (upload.Pending, error)
	Status(ctx context.Context, owner, id string) (upload.Pending, error)
	Append(ctx context.Context, owner, id string, offset int64, body io.Reader, n int64) (upload.Pending, *upload.Result, error)
	Cancel(ctx context.Context, owner, id string) error
	// Known names the hashes the library already holds (ADR 0034).
	Known(ctx context.Context, hashes []string) ([]string, error)
}

// IsUpload reports whether a request is a file upload, which outlives the
// normal request timeout: two gigabytes over a home connection is minutes,
// and the server exempts it on the strength of this, before chi has routed
// anything — the same arrangement as IsDryRun.
func IsUpload(r *http.Request) bool {
	switch r.Method {
	case http.MethodPut:
		return strings.HasSuffix(r.URL.Path, "/api/upload")
	case http.MethodPatch:
		// A chunk is four mebibytes, which on a phone's upstream can still
		// be longer than the timeout, and the last one waits for the indexer.
		return strings.Contains(r.URL.Path, "/api/uploads/")
	}
	return false
}

// uploadStatus tells the interface whether to offer upload at all.
func (a *API) uploadStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.IdentityFromContext(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	enabled := a.Uploads != nil && a.Uploads.Enabled(r.Context())
	writeJSON(w, map[string]interface{}{"enabled": enabled, "max_bytes": upload.MaxBytes})
}

// uploadFile takes one file as the raw request body. The name, the browser's
// modification time and the upload session travel in the query, so the body
// is the file and nothing else — no multipart parsing, no copy in memory.
//
//	PUT /api/upload?name=IMG_1234.jpg&size=2481234&modified=1714831800000&session=<id>
//
// size stands in for a Content-Length a proxy dropped — Apache forwards
// request bodies chunked — and is held to just as strictly: the upload fails
// unless exactly that many bytes arrive.
func (a *API) uploadFile(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if a.Uploads == nil {
		http.Error(w, upload.ErrOff.Error(), http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	var modified time.Time
	if ms, err := strconv.ParseInt(q.Get("modified"), 10, 64); err == nil && ms > 0 {
		modified = time.UnixMilli(ms)
	}
	size := r.ContentLength
	if size < 0 {
		if n, err := strconv.ParseInt(q.Get("size"), 10, 64); err == nil && n >= 0 {
			size = n
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, upload.MaxBytes+1)
	res, err := a.Uploads.Upload(r.Context(), upload.Request{
		Owner:    u.Key,
		Session:  q.Get("session"),
		Name:     q.Get("name"),
		Modified: modified,
		Size:     size,
		Body:     r.Body,
	})
	if err != nil {
		status := uploadErrorStatus(err)
		if status == http.StatusInternalServerError {
			slog.Error("upload", "name", q.Get("name"), "err", err)
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeResult(w, res)
}

// writeResult answers a finished file: 201 when it was added, 200 when the
// library already held it and nothing was written.
func writeResult(w http.ResponseWriter, res upload.Result) {
	w.Header().Set("Content-Type", "application/json")
	if res.Duplicate {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, res)
}

// beginUpload starts a resumable upload (ADR 0033).
//
//	POST /api/uploads {"name": "IMG_1234.jpg", "size": 2481234, "modified": 1714831800000, "session": "<id>"}
//	→ 201 {"id": "<upload id>", "offset": 0, "size": 2481234}
func (a *API) beginUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := a.uploader(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     string `json:"name"`
		Size     int64  `json:"size"`
		Modified int64  `json:"modified"`
		Session  string `json:"session"`
		// Album false is a sync client's upload: no Album, no session
		// (ADR 0034). Absent means true, as for the browser.
		Album *bool `json:"album"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	var modified time.Time
	if in.Modified > 0 {
		modified = time.UnixMilli(in.Modified)
	}
	p, err := a.Uploads.Begin(r.Context(), upload.Request{
		Owner: u.Key, Session: in.Session, Name: in.Name, Modified: modified, Size: in.Size,
		NoAlbum: in.Album != nil && !*in.Album,
	})
	if err != nil {
		writeUploadError(w, in.Name, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, p)
}

// knownUploads tells a sync client which of its files the library already
// holds, so it can skip them before sending a byte (ADR 0034).
//
//	POST /api/uploads/known {"hashes": ["<sha256 hex>", ...]}
//	→ 200 {"known": ["<sha256 hex>", ...]}
func (a *API) knownUploads(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.uploader(w, r); !ok {
		return
	}
	var in struct {
		Hashes []string `json:"hashes"`
	}
	// 1000 hashes of 64 characters, quoted and separated, with room to spare.
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	known, err := a.Uploads.Known(r.Context(), in.Hashes)
	if err != nil {
		writeUploadError(w, "", err)
		return
	}
	writeJSON(w, map[string][]string{"known": known})
}

// uploadProgress says how far an upload got, for a client resuming it.
func (a *API) uploadProgress(w http.ResponseWriter, r *http.Request) {
	u, ok := a.uploader(w, r)
	if !ok {
		return
	}
	p, err := a.Uploads.Status(r.Context(), u.Key, chi.URLParam(r, "id"))
	if err != nil {
		writeUploadError(w, "", err)
		return
	}
	writeJSON(w, p)
}

// appendUpload adds one chunk.
//
//	PATCH /api/uploads/{id}?offset=4194304&length=4194304
//
// length stands in for a Content-Length a proxy dropped, as size does for
// the one-shot route. The answer is 200 with the new offset while bytes are
// missing; once the last one is in, the finished file's answer, as from
// PUT /api/upload. An offset other than the server's is 409 with the right
// one, and the client carries on from there.
func (a *API) appendUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := a.uploader(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		http.Error(w, "offset is required", http.StatusBadRequest)
		return
	}
	n := r.ContentLength
	if n < 0 {
		if v, err := strconv.ParseInt(q.Get("length"), 10, 64); err == nil && v >= 0 {
			n = v
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, upload.MaxChunkBytes+1)
	p, res, err := a.Uploads.Append(r.Context(), u.Key, chi.URLParam(r, "id"), offset, r.Body, n)
	var off *upload.OffsetError
	switch {
	case errors.As(err, &off):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, p)
	case err != nil:
		writeUploadError(w, "", err)
	case res != nil:
		writeResult(w, *res)
	default:
		writeJSON(w, p)
	}
}

// cancelUpload drops an upload in progress.
func (a *API) cancelUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := a.uploader(w, r)
	if !ok {
		return
	}
	if err := a.Uploads.Cancel(r.Context(), u.Key, chi.URLParam(r, "id")); err != nil {
		writeUploadError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) uploader(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	if a.Uploads == nil {
		http.Error(w, upload.ErrOff.Error(), http.StatusServiceUnavailable)
		return nil, false
	}
	return u, true
}

func writeUploadError(w http.ResponseWriter, name string, err error) {
	status := uploadErrorStatus(err)
	if status == http.StatusInternalServerError {
		slog.Error("upload", "name", name, "err", err)
	}
	http.Error(w, err.Error(), status)
}

// uploadErrorStatus maps a refusal to the status the interface explains.
func uploadErrorStatus(err error) int {
	switch {
	case errors.Is(err, upload.ErrOff):
		return http.StatusServiceUnavailable
	case errors.Is(err, upload.ErrBadRequest), errors.Is(err, upload.ErrIncomplete):
		return http.StatusBadRequest
	case errors.Is(err, upload.ErrUnsupported):
		return http.StatusUnsupportedMediaType
	case errors.Is(err, upload.ErrLengthRequired):
		return http.StatusLengthRequired
	case errors.Is(err, upload.ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, upload.ErrNoSpace):
		return http.StatusInsufficientStorage
	case errors.Is(err, upload.ErrNotIndexed):
		return http.StatusUnprocessableEntity
	case errors.Is(err, upload.ErrNoUpload):
		return http.StatusNotFound
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusInternalServerError
}
