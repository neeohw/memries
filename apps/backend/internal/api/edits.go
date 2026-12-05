package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/library"
)

// Editor is what an admin does to files already in the library: delete to
// the trash, restore or empty it, correct a date (ADR 0035).
type Editor interface {
	Delete(ctx context.Context, keys []string) (int, []library.Refusal)
	Trash(ctx context.Context) ([]db.Trashed, error)
	Restore(ctx context.Context, key string) error
	Purge(ctx context.Context, key string) error
	SetDate(ctx context.Context, key, local string) (*db.Photo, error)
}

// IsEdit reports a request that rewrites a file and indexes it again — a
// date correction or a restore — which can outlive the server's request
// timeout on a long clip, like an upload.
func IsEdit(r *http.Request) bool {
	p := r.URL.Path
	return (r.Method == http.MethodPut && strings.HasPrefix(p, "/api/admin/photos/") && strings.HasSuffix(p, "/date")) ||
		(r.Method == http.MethodPost && strings.HasPrefix(p, "/api/admin/trash/") && strings.HasSuffix(p, "/restore"))
}

func (a *API) editRoutes(r chi.Router) {
	r.Post("/photos/delete", a.deletePhotos)
	r.Put("/photos/{id}/date", a.setPhotoDate)
	r.Get("/trash", a.listTrash)
	r.Post("/trash/{id}/restore", a.restorePhoto)
	r.Delete("/trash/{id}", a.purgePhoto)
}

func (a *API) deletePhotos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		http.Error(w, "ids required", http.StatusBadRequest)
		return
	}
	if len(body.IDs) > 1000 {
		http.Error(w, "at most 1000 at once", http.StatusBadRequest)
		return
	}
	n, refused := a.Edits.Delete(r.Context(), body.IDs)
	if refused == nil {
		refused = []library.Refusal{}
	}
	writeJSON(w, map[string]any{"deleted": n, "refused": refused, "days": library.TrashDays})
}

func (a *API) setPhotoDate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TakenAtLocal string `json:"taken_at_local"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "taken_at_local required", http.StatusBadRequest)
		return
	}
	p, err := a.Edits.SetDate(r.Context(), chi.URLParam(r, "id"), body.TakenAtLocal)
	if err != nil {
		editError(w, err)
		return
	}
	writeJSON(w, p)
}

func (a *API) listTrash(w http.ResponseWriter, r *http.Request) {
	items, err := a.Edits.Trash(r.Context())
	if err != nil {
		editError(w, err)
		return
	}
	if items == nil {
		items = []db.Trashed{}
	}
	writeJSON(w, map[string]any{"items": items, "days": library.TrashDays})
}

func (a *API) restorePhoto(w http.ResponseWriter, r *http.Request) {
	if err := a.Edits.Restore(r.Context(), chi.URLParam(r, "id")); err != nil {
		editError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) purgePhoto(w http.ResponseWriter, r *http.Request) {
	if err := a.Edits.Purge(r.Context(), chi.URLParam(r, "id")); err != nil {
		editError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func editError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, db.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, library.ErrBadDate):
		status = http.StatusBadRequest
	case errors.Is(err, library.ErrNoDateTag):
		status = http.StatusUnsupportedMediaType
	case errors.Is(err, library.ErrNotWritable), errors.Is(err, library.ErrOccupied):
		status = http.StatusConflict
	case errors.Is(err, library.ErrNoExiftool):
		status = http.StatusServiceUnavailable
	}
	http.Error(w, err.Error(), status)
}
