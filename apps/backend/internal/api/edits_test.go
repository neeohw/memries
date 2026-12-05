package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/library"
)

type fakeEditor struct {
	deleted  []string
	dated    string
	restored string
	purged   string
	err      error
}

func (f *fakeEditor) Delete(_ context.Context, keys []string) (int, []library.Refusal) {
	f.deleted = keys
	return len(keys) - 1, []library.Refusal{{Key: keys[len(keys)-1], Reason: "not writable"}}
}
func (f *fakeEditor) Trash(context.Context) ([]db.Trashed, error) {
	return []db.Trashed{{Photo: db.Photo{Key: "p1"}, FromPath: "src/a.jpg"}}, nil
}
func (f *fakeEditor) Restore(_ context.Context, key string) error { f.restored = key; return f.err }
func (f *fakeEditor) Purge(_ context.Context, key string) error   { f.purged = key; return f.err }
func (f *fakeEditor) SetDate(_ context.Context, key, local string) (*db.Photo, error) {
	f.dated = key + "@" + local
	if f.err != nil {
		return nil, f.err
	}
	return &db.Photo{Key: key, TakenAtLocal: local}, nil
}

func TestEditRoutesAreForAdmins(t *testing.T) {
	serve := func(ed *fakeEditor, admin bool, method, target, body string) *httptest.ResponseRecorder {
		a := &API{Edits: ed, Sources: &fakeSources{}, IsAdmin: func(string) bool { return admin }}
		rec := httptest.NewRecorder()
		uploadRouter(a).ServeHTTP(rec, withUser(httptest.NewRequest(method, target, strings.NewReader(body)), "k"))
		return rec
	}

	ed := &fakeEditor{}
	if rec := serve(ed, false, http.MethodPost, "/admin/photos/delete", `{"ids":["p1"]}`); rec.Code != http.StatusForbidden || ed.deleted != nil {
		t.Fatalf("reader deleted: %d", rec.Code)
	}
	rec := serve(ed, true, http.MethodPost, "/admin/photos/delete", `{"ids":["p1","p2"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":1`) ||
		!strings.Contains(rec.Body.String(), `"reason":"not writable"`) || !strings.Contains(rec.Body.String(), `"days":60`) {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(ed, true, http.MethodPost, "/admin/photos/delete", `{"ids":[]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty delete: %d", rec.Code)
	}

	rec = serve(ed, true, http.MethodPut, "/admin/photos/p1/date", `{"taken_at_local":"2024-05-04T12:00"}`)
	if rec.Code != http.StatusOK || ed.dated != "p1@2024-05-04T12:00" {
		t.Fatalf("date: %d %s", rec.Code, ed.dated)
	}
	for err, want := range map[error]int{
		library.ErrBadDate:     http.StatusBadRequest,
		library.ErrNoDateTag:   http.StatusUnsupportedMediaType,
		library.ErrNotWritable: http.StatusConflict,
		library.ErrNoExiftool:  http.StatusServiceUnavailable,
		db.ErrNotFound:         http.StatusNotFound,
	} {
		if rec := serve(&fakeEditor{err: err}, true, http.MethodPut, "/admin/photos/p1/date", `{}`); rec.Code != want {
			t.Errorf("%v: %d, want %d", err, rec.Code, want)
		}
	}

	if rec := serve(ed, true, http.MethodGet, "/admin/trash", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "src/a.jpg") {
		t.Fatalf("trash: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(ed, true, http.MethodPost, "/admin/trash/p1/restore", ""); rec.Code != http.StatusNoContent || ed.restored != "p1" {
		t.Fatalf("restore: %d", rec.Code)
	}
	if rec := serve(&fakeEditor{err: library.ErrOccupied}, true, http.MethodPost, "/admin/trash/p1/restore", ""); rec.Code != http.StatusConflict {
		t.Errorf("occupied restore: %d", rec.Code)
	}
	if rec := serve(ed, true, http.MethodDelete, "/admin/trash/p1", ""); rec.Code != http.StatusNoContent || ed.purged != "p1" {
		t.Fatalf("purge: %d", rec.Code)
	}
}

func TestIsEditExemptsOnlyTheSlowEdits(t *testing.T) {
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPut, "/api/admin/photos/p1/date", true},
		{http.MethodPost, "/api/admin/trash/p1/restore", true},
		{http.MethodPost, "/api/admin/photos/delete", false},
		{http.MethodGet, "/api/admin/trash", false},
	} {
		if got := IsEdit(httptest.NewRequest(c.method, c.path, nil)); got != c.want {
			t.Errorf("%s %s = %v", c.method, c.path, got)
		}
	}
}
