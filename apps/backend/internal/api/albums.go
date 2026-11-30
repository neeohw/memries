package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/memries/memries/internal/auth"
	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/sources"
)

func libraryStatus(err error) int {
	if errors.Is(err, db.ErrNotFound) {
		return http.StatusNotFound
	}
	if errors.Is(err, db.ErrForbidden) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

func (a *API) albums(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	views, err := a.DB.ListAlbums(r.Context(), u.Key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]interface{}{"albums": views})
}

func (a *API) createAlbum(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		Name string `json:"name"`
		// PhotoIDs fills the new Album in the same request, so an album made
		// from a selection is one operation rather than a create that can be
		// followed by a failed fill (ADR 0018).
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		http.Error(w, "album name is required", http.StatusBadRequest)
		return
	}
	view, err := a.DB.CreateAlbumWithPhotos(r.Context(), u.Key, body.Name, body.PhotoIDs)
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, view)
}

// deleteAlbums removes a selection of the reader's Albums. The Photos in them
// are untouched — an Album groups the library, it does not own it.
func (a *API) deleteAlbums(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ids := r.URL.Query()["id"]
	if len(ids) == 0 {
		http.Error(w, "at least one album id is required", http.StatusBadRequest)
		return
	}
	deleted, err := a.DB.DeleteAlbums(r.Context(), u.Key, ids)
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, map[string]any{"deleted": deleted})
}

func (a *API) album(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	detail, err := a.DB.GetAlbumView(r.Context(), u.Key, chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, detail)
}

func (a *API) addAlbumPhoto(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Accepts one photo or many on the same route (ADR 0018): `photo_id` is
	// what the single-photo menu has always sent, `photo_ids` is what a
	// selection sends. Keeping one route means the album view comes back the
	// same shape either way.
	var body struct {
		PhotoID  string   `json:"photo_id"`
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "photo_id required", http.StatusBadRequest)
		return
	}

	albumID := chi.URLParam(r, "id")
	var view *db.AlbumView
	var err error
	switch {
	case len(body.PhotoIDs) > 0:
		view, err = a.DB.AddPhotosToAlbum(r.Context(), u.Key, albumID, body.PhotoIDs)
	case strings.TrimSpace(body.PhotoID) != "":
		view, err = a.DB.AddPhotoToAlbum(r.Context(), u.Key, albumID, body.PhotoID)
	default:
		http.Error(w, "photo_id required", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, view)
}

// setFavorites favorites or unfavorites a whole selection (ADR 0018).
//
// The store scopes the update to the Owner, so a foreign id changes nothing
// and comes back as 403 rather than a partial success.
func (a *API) setFavorites(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		IDs      []string `json:"ids"`
		Favorite bool     `json:"favorite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if len(body.IDs) == 0 {
		http.Error(w, "ids required", http.StatusBadRequest)
		return
	}
	if len(body.IDs) > db.MaxBatchPhotos {
		http.Error(w, "too many photos", http.StatusBadRequest)
		return
	}
	updated, err := a.DB.SetFavorites(r.Context(), u.Key, body.IDs, body.Favorite)
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, map[string]any{"updated": updated, "favorite": body.Favorite})
}

func (a *API) removeAlbumPhoto(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	view, err := a.DB.RemovePhotoFromAlbum(r.Context(), u.Key, chi.URLParam(r, "id"), chi.URLParam(r, "photoId"))
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, view)
}

func (a *API) setFavorite(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		Favorite bool `json:"favorite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	p, err := a.DB.SetFavorite(r.Context(), u.Key, chi.URLParam(r, "id"), body.Favorite)
	if err != nil {
		http.Error(w, err.Error(), libraryStatus(err))
		return
	}
	writeJSON(w, p)
}

func (a *API) e2eReset(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := a.DB.ClearOwnerAlbumsAndFavorites(r.Context(), u.Key); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"})
}

/*
downloadAlbum streams the Album's Originals as a ZIP.

Owner-scoped through GetAlbumView, which is where the Album's ownership is
already enforced: Albums are per-reader (ADR 0020), so one reader cannot
download another's.

Originals only. Where /api/original substitutes a rendition or a thumbnail
when the file will not open, this does not — a download that quietly contains
a 1024px JPEG in place of the photo is worse than one that is missing it, and
the reader has no way to tell. An unreadable file is logged and skipped.

The response headers wait for the first file to open. Once a byte of the body
is written the status is spent, so this is the only chance to answer an Album
whose Originals are all unreachable — a sleeping NAS — with an error instead
of a truncated archive.
*/
func (a *API) downloadAlbum(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	detail, err := a.DB.GetAlbumView(r.Context(), u.Key, chi.URLParam(r, "id"))
	if err != nil {
		writeAlbumError(w, err)
		return
	}
	if len(detail.Photos) == 0 {
		http.Error(w, "album has no photos", http.StatusNotFound)
		return
	}

	paths := make([]string, len(detail.Photos))
	for i := range detail.Photos {
		paths[i] = detail.Photos[i].Storage.Path
	}
	names := zipEntryNames(paths)

	var zw *zip.Writer
	skipped := 0
	for i := range detail.Photos {
		photo := detail.Photos[i]
		rc, err := a.openOriginal(r.Context(), photo)
		if err != nil {
			skipped++
			slog.Warn("album download: skipping a photo",
				"album", detail.ID, "photo", photo.Key, "path", photo.Storage.Path, "err", err)
			continue
		}
		if zw == nil {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", contentDisposition(detail.Name))
			// No Content-Length. It could be computed from size_bytes, since
			// stored entries add a fixed overhead per file — but a file whose
			// size on the Source no longer matches the catalog would then make
			// the length a lie, and a browser truncates or rejects the
			// download rather than reporting a byte count that drifted. An
			// unknown size costs a progress bar; a wrong one costs the file.
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			zw = zip.NewWriter(w)
		}
		if err := a.writeZipEntry(zw, names[i], photo, rc); err != nil {
			rc.Close()
			// The archive is already on the wire, so there is no status left
			// to send. Stop and let the client see a truncated file, which is
			// what every other streaming download does.
			slog.Warn("album download: entry failed mid-stream",
				"album", detail.ID, "photo", photo.Key, "err", err)
			return
		}
		rc.Close()
		// Each Original may be a slow read from a NAS, so let the bytes go as
		// they are ready instead of sitting in the server's buffer.
		if f, flushable := w.(http.Flusher); flushable {
			f.Flush()
		}
	}

	if zw == nil {
		http.Error(w, "no photo in this album could be read", http.StatusBadGateway)
		return
	}
	if err := zw.Close(); err != nil {
		slog.Warn("album download: closing the archive", "album", detail.ID, "err", err)
		return
	}
	if skipped > 0 {
		slog.Warn("album download finished with gaps",
			"album", detail.ID, "skipped", skipped, "of", len(detail.Photos))
	}
}

// writeZipEntry copies one Original into the archive.
func (a *API) writeZipEntry(zw *zip.Writer, name string, photo db.Photo, rc io.Reader) error {
	header := &zip.FileHeader{
		Name: name,
		// Stored: see albumzip.go. Also keeps the copy a copy, so a large
		// video does not pin a compressor's window on a 1.9GB box.
		Method:   zip.Store,
		Modified: photo.TakenAt,
	}
	header.SetMode(0o644)
	entry, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, rc)
	return err
}

/*
openOriginal opens a Photo's own bytes, and nothing else.

The Source store for a Photo that came from a Folder, the server's own store
otherwise — the same choice /api/original makes, without its fallbacks.
*/
func (a *API) openOriginal(ctx context.Context, photo db.Photo) (io.ReadCloser, error) {
	store := a.Store
	if photo.Storage.Backend == sources.Backend && a.SourceStore != nil {
		store = a.SourceStore
	}
	if store == nil {
		return nil, fmt.Errorf("no store for backend %q", photo.Storage.Backend)
	}
	return store.Get(ctx, photo.Storage.Path)
}

// writeAlbumError maps the store's sentinels onto statuses.
func writeAlbumError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, db.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
