package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/memries/memries/internal/db"
)

// Starting a run walks every Source and renders thumbnails for what it finds,
// which on a single-board computer is minutes of the machine. Only an admin
// may ask for it, and since the splash no longer asks on anyone's behalf this
// endpoint is the last way a reader could have set one off (ADR 0004).
func TestStartIndexIsAdminOnly(t *testing.T) {
	a := &API{IsAdmin: func(email string) bool { return email == "admin@example.com" }}
	r := chi.NewRouter()
	a.Routes(r)

	for _, tc := range []struct {
		name  string
		email string
		want  int
	}{
		// 503 rather than 202 because this API has no coordinator wired: it is
		// how we know the request got past the admin check.
		{"an admin", "admin@example.com", http.StatusServiceUnavailable},
		{"a reader", "reader@example.com", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/index", nil)
			req = req.WithContext(withUserEmail(req, tc.email))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestStartIndexRefusesWithoutASession(t *testing.T) {
	a := &API{IsAdmin: func(string) bool { return true }}
	r := chi.NewRouter()
	a.Routes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/index", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", w.Code)
	}
}

// Stopping is admin-only for the same reason starting is: one reader should
// not be able to cut short a scan someone else asked for.
func TestStopIndexIsAdminOnly(t *testing.T) {
	a := &API{IsAdmin: func(email string) bool { return email == "admin@example.com" }}
	r := chi.NewRouter()
	a.Routes(r)

	for _, tc := range []struct {
		name  string
		email string
		want  int
	}{
		{"an admin", "admin@example.com", http.StatusServiceUnavailable},
		{"a reader", "reader@example.com", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/index/stop", nil)
			req = req.WithContext(withUserEmail(req, tc.email))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

// The list names paths on the server's disk and why each was refused. That is
// the folder configuration's business, like starting a scan, rather than a
// reader's (ADR 0023).
func TestIndexFailuresIsAdminOnly(t *testing.T) {
	lib := &fakeLibrary{
		photos: map[string]*db.Photo{},
		albums: map[string]*db.AlbumView{},
		failures: []db.IndexFailure{
			{Path: "src-1/broken.jpg", Kind: db.IndexFailureFile, Error: "unsupported format"},
		},
	}
	a := &API{DB: lib, IsAdmin: func(email string) bool { return email == "admin@example.com" }}
	r := chi.NewRouter()
	a.Routes(r)

	for _, tc := range []struct {
		name  string
		email string
		want  int
	}{
		{"an admin", "admin@example.com", http.StatusOK},
		{"a reader", "reader@example.com", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/index/failures", nil)
			req = req.WithContext(withUserEmail(req, tc.email))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestIndexFailuresNamesEachFileAndWhy(t *testing.T) {
	lib := &fakeLibrary{
		photos: map[string]*db.Photo{},
		albums: map[string]*db.AlbumView{},
		failures: []db.IndexFailure{
			{Path: "src-1/broken.heic", Kind: db.IndexFailureFile, Error: "render vips: heifload"},
			{Path: "src-2", Kind: db.IndexFailureSource, Error: "dial tcp: connection refused"},
		},
	}
	a := &API{DB: lib, IsAdmin: func(string) bool { return true }}
	r := chi.NewRouter()
	a.Routes(r)

	req := httptest.NewRequest(http.MethodGet, "/index/failures", nil)
	req = req.WithContext(withUserEmail(req, "admin@example.com"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}

	var body struct {
		Failures []db.IndexFailure `json:"failures"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Failures) != 2 {
		t.Fatalf("failures = %+v", body.Failures)
	}
	// An unreadable folder and an unreadable file are counted together in
	// `failed` but they are not the same news.
	if body.Failures[1].Kind != db.IndexFailureSource {
		t.Errorf("kind = %q, want %q", body.Failures[1].Kind, db.IndexFailureSource)
	}
	if body.Failures[0].Error == "" {
		t.Error("want the reason, not just the path")
	}
	if lib.failureLimit != db.MaxIndexFailures {
		t.Errorf("limit = %d, want the cap %d", lib.failureLimit, db.MaxIndexFailures)
	}
}

// An empty list is [] rather than null, so the interface can count it without
// checking for nothing first.
func TestIndexFailuresAnswersAnEmptyListNotNull(t *testing.T) {
	a := &API{
		DB:      &fakeLibrary{photos: map[string]*db.Photo{}, albums: map[string]*db.AlbumView{}},
		IsAdmin: func(string) bool { return true },
	}
	r := chi.NewRouter()
	a.Routes(r)
	req := httptest.NewRequest(http.MethodGet, "/index/failures", nil)
	req = req.WithContext(withUserEmail(req, "admin@example.com"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Body.String(); !strings.Contains(got, `"failures":[]`) {
		t.Errorf("body %q, want an empty array", got)
	}
}
