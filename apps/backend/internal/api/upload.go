package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/memries/memries/internal/auth"
	"github.com/memries/memries/internal/upload"
)

// Uploader places a reader's file in the library (ADR 0033).
type Uploader interface {
	Enabled(ctx context.Context) bool
	Upload(ctx context.Context, req upload.Request) (upload.Result, error)
}

// IsUpload reports whether a request is a file upload, which outlives the
// normal request timeout: two gigabytes over a home connection is minutes,
// and the server exempts it on the strength of this, before chi has routed
// anything — the same arrangement as IsDryRun.
func IsUpload(r *http.Request) bool {
	return r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/api/upload")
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
	w.Header().Set("Content-Type", "application/json")
	if res.Duplicate {
		// Already in the library: nothing was written, and the reader is
		// told so rather than shown a second copy that does not exist.
		w.WriteHeader(http.StatusConflict)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, res)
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
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusInternalServerError
}
