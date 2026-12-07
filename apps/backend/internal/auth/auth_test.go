package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/memries/memries/internal/config"
	"github.com/memries/memries/internal/db"
)

type memUsers struct {
	mu      sync.Mutex
	upserts int
	byEmail map[string]*db.User
}

func newMemUsers() *memUsers {
	return &memUsers{byEmail: map[string]*db.User{}}
}

func (m *memUsers) GetUserByEmail(_ context.Context, email string) (*db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.byEmail[email]
	if !ok {
		return nil, db.ErrNotFound
	}
	return u, nil
}

func (m *memUsers) UpsertUserByEmail(_ context.Context, email, name string) (*db.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.upserts++
	u, ok := m.byEmail[email]
	if !ok {
		u = &db.User{Key: "key-" + email, Email: email, Name: name}
		m.byEmail[email] = u
	}
	return u, nil
}

func (m *memUsers) SetUserLocale(_ context.Context, key, locale string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.byEmail {
		if u.Key == key {
			u.Locale = locale
			return nil
		}
	}
	return db.ErrNotFound
}

func testAuth(t *testing.T, store UserStore, edit func(*config.Config)) *Auth {
	t.Helper()
	cfg := &config.Config{}
	cfg.Auth.Mode = config.AuthModeProxy
	cfg.Auth.HeaderEmail = "Remote-Email"
	cfg.Auth.HeaderUser = "Remote-User"
	cfg.Auth.HeaderName = "Remote-Name"
	cfg.Admins.Emails = []string{"admin@example.com"}
	if edit != nil {
		edit(cfg)
	}
	a, err := New(cfg, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// seen records the identity the middleware resolved, so the tests can assert
// on what the handlers behind it would get.
func seen(a *Auth) (http.Handler, *Identity) {
	got := &Identity{}
	h := a.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if id, ok := IdentityFromContext(r.Context()); ok {
			*got = *id
		}
	}))
	return h, got
}

func TestMiddlewareTakesTheIdentityTheProxyAsserts(t *testing.T) {
	a := testAuth(t, newMemUsers(), nil)
	h, got := seen(a)

	req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	req.Header.Set("Remote-Email", "Reader@Example.com")
	req.Header.Set("Remote-Name", "A Reader")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	// Lowercased, because admins.emails is and because the catalog keys on it.
	if got.Email != "reader@example.com" {
		t.Errorf("email = %q", got.Email)
	}
	if got.Name != "A Reader" || got.Key == "" {
		t.Errorf("identity = %+v", got)
	}
}

// The one mistake this package must not make. A request without a header is a
// proxy that is not in front of this server, not an anonymous visitor.
func TestMiddlewareRefusesARequestWithNoIdentity(t *testing.T) {
	a := testAuth(t, newMemUsers(), nil)
	h, _ := seen(a)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/photos", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", w.Code)
	}
	// The message names the header, because the fix is in the proxy's config
	// and whoever reads this is looking for which line to add.
	if !strings.Contains(w.Body.String(), "Remote-Email") {
		t.Errorf("body %q, want it to name the header", w.Body.String())
	}
}

// A tinyauth instance configured without email addresses still has usernames,
// and locking those people out would be a worse answer than keying on them.
func TestMiddlewareFallsBackToTheUsername(t *testing.T) {
	a := testAuth(t, newMemUsers(), nil)
	h, got := seen(a)

	req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	req.Header.Set("Remote-User", "Maarten")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if got.Email != "maarten" || got.Name != "Maarten" {
		t.Errorf("identity = %+v", got)
	}
}

// With trusted_proxy_ips set, a header is only an identity from the proxy.
// Anything else on the network claiming to be someone is refused, which is the
// second line of defence behind "only the proxy can reach this".
func TestMiddlewareRefusesIdentityFromAnUntrustedPeer(t *testing.T) {
	a := testAuth(t, newMemUsers(), func(c *config.Config) {
		c.Auth.TrustedProxyIPs = []string{"10.0.0.0/24"}
	})
	h, _ := seen(a)

	for _, tc := range []struct {
		name string
		from string
		want int
	}{
		{"the proxy", "10.0.0.5:4321", http.StatusOK},
		{"something else on the LAN", "192.168.68.20:4321", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
			req.Header.Set("Remote-Email", "intruder@example.com")
			req.RemoteAddr = tc.from
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

// The peer is the connection, never a header. nginx names the browser in
// X-Real-IP and X-Forwarded-For; reading those would refuse the proxy, and
// would let a client that reaches the server directly pose as the proxy.
func TestTrustedPeerIsTheConnectionNotAForwardingHeader(t *testing.T) {
	a := testAuth(t, newMemUsers(), func(c *config.Config) {
		c.Auth.TrustedProxyIPs = []string{"127.0.0.1"}
	})
	h, _ := seen(a)

	for _, tc := range []struct {
		name string
		from string
		says string
		want int
	}{
		{"the proxy, forwarding a browser", "127.0.0.1:4321", "192.168.68.65", http.StatusOK},
		{"a browser, naming the proxy", "192.168.68.65:4321", "127.0.0.1", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
			req.Header.Set("Remote-Email", "you@example.com")
			req.Header.Set("X-Real-IP", tc.says)
			req.Header.Set("X-Forwarded-For", tc.says)
			req.RemoteAddr = tc.from
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestNewRefusesWithoutAMode(t *testing.T) {
	cfg := &config.Config{}
	if _, err := New(cfg, newMemUsers(), nil); err == nil {
		t.Fatal("want an error when auth.mode is not set")
	}
}

// Running with no authentication at all: every request is the one configured
// person, and that person is an admin (ADR 0032).
func TestWithoutAuthenticationEveryRequestIsTheDefaultAdmin(t *testing.T) {
	users := newMemUsers()
	a := testAuth(t, users, func(c *config.Config) {
		c.Auth.Mode = config.AuthModeNone
		c.Auth.DefaultEmail = "local@memries"
	})
	h, got := seen(a)

	// No headers at all, which in proxy mode would be a 401.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/photos", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if got.Email != "local@memries" || got.Key == "" {
		t.Errorf("identity = %+v", got)
	}
}

// Headers are not read in this mode. Honouring one would let a request pick
// which account owns the albums it creates, which is a distinction this mode
// does not otherwise have — and it would be the only way to get a second
// identity into a catalog that is supposed to have one.
func TestWithoutAuthenticationHeadersAreIgnored(t *testing.T) {
	a := testAuth(t, newMemUsers(), func(c *config.Config) {
		c.Auth.Mode = config.AuthModeNone
		c.Auth.DefaultEmail = "local@memries"
	})
	h, got := seen(a)

	req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	req.Header.Set("Remote-Email", "someone@example.com")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got.Email != "local@memries" {
		t.Errorf("email = %q, want the configured default", got.Email)
	}
}

// The row is what owns albums and holds the chosen language. It is created the
// first time someone appears and then left alone: a write per request would be
// a write per thumbnail.
func TestMiddlewareRecordsAnIdentityOnceNotPerRequest(t *testing.T) {
	users := newMemUsers()
	a := testAuth(t, users, nil)
	h, _ := seen(a)

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
		req.Header.Set("Remote-Email", "reader@example.com")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if users.upserts != 1 {
		t.Errorf("upserts = %d, want 1", users.upserts)
	}
}

func TestMeReportsAdminAndWhereToSignOut(t *testing.T) {
	users := newMemUsers()
	a := testAuth(t, users, func(c *config.Config) {
		c.Auth.LogoutURL = "https://auth.example.com/logout"
	})

	for _, tc := range []struct {
		email string
		admin bool
	}{
		{"admin@example.com", true},
		{"reader@example.com", false},
	} {
		t.Run(tc.email, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
			req.Header.Set("Remote-Email", tc.email)
			w := httptest.NewRecorder()
			a.Middleware(http.HandlerFunc(a.MeHandler)).ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			var body struct {
				Email     string `json:"email"`
				Admin     bool   `json:"admin"`
				LogoutURL string `json:"logout_url"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Email != tc.email || body.Admin != tc.admin {
				t.Errorf("me = %+v, want admin %v", body, tc.admin)
			}
			// Signing out is the proxy's business; this is the only way the
			// Account page can offer it at all.
			if body.LogoutURL != "https://auth.example.com/logout" {
				t.Errorf("logout_url = %q", body.LogoutURL)
			}
		})
	}
}
