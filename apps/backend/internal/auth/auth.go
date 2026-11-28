// Package auth decides who is asking, and nothing else.
//
// Memries authenticates nobody. There is no password here, no session, no
// cookie and no sign-in form. `auth.mode` says where identity comes from
// instead (ADR 0032):
//
//   - "proxy": a forward-auth proxy in front — tinyauth on the box this was
//     built for — asserts it in request headers, which this package reads.
//     That makes the deployment part of the security model: a header is an
//     identity only because nothing but the proxy can set one.
//   - "none": nobody is authenticated and nobody is told apart. Every request
//     is `auth.default_email`, who is an admin, and headers are ignored
//     outright so nothing can sway which account owns an album.
//
// Authorization that remains is one bit: whether the asserted email is in
// `admins.emails`, which is what may manage folders and start a scan. In
// "none" mode that is everyone, because there is only one person.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/memries/memries/internal/config"
	"github.com/memries/memries/internal/db"
)

type ctxKey int

const identityKey ctxKey = 1

// Identity is who the proxy says is asking.
type Identity struct {
	// Key is the catalog's stable id for them, derived from Email.
	Key   string `json:"-"`
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

// UserStore is the slice of the catalog this package needs. Narrowing it keeps
// the handlers testable without a database.
type UserStore interface {
	GetUserByEmail(ctx context.Context, email string) (*db.User, error)
	UpsertUserByEmail(ctx context.Context, email, name string) (*db.User, error)
	SetUserLocale(ctx context.Context, key, locale string) error
}

type Auth struct {
	cfg *config.Config
	db  UserStore
	log *slog.Logger

	// trusted is the parsed form of auth.trusted_proxy_ips. Empty means any
	// peer may assert an identity, which is correct when only the proxy can
	// reach the server.
	trusted []*net.IPNet

	// known caches the catalog row per email, so an identity is upserted once
	// per process rather than once per request. A household is small; this is
	// bounded by the number of people who have ever signed in since start-up.
	mu    sync.Mutex
	known map[string]*db.User
}

func New(cfg *config.Config, store UserStore, log *slog.Logger) (*Auth, error) {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	nets, err := parseTrusted(cfg.Auth.TrustedProxyIPs)
	if err != nil {
		return nil, err
	}
	switch cfg.Auth.Mode {
	case config.AuthModeProxy, config.AuthModeNone:
	default:
		// config.validate refuses this too; here so a caller that builds a
		// Config by hand cannot end up trusting headers it never opted into.
		return nil, errors.New("auth.mode must be " + config.AuthModeProxy +
			" or " + config.AuthModeNone)
	}
	return &Auth{
		cfg:     cfg,
		db:      store,
		log:     log,
		trusted: nets,
		known:   map[string]*db.User{},
	}, nil
}

func parseTrusted(values []string) ([]*net.IPNet, error) {
	nets := make([]*net.IPNet, 0, len(values))
	for _, v := range values {
		if _, n, err := net.ParseCIDR(v); err == nil {
			nets = append(nets, n)
			continue
		}
		ip := net.ParseIP(v)
		if ip == nil {
			return nil, errors.New("auth.trusted_proxy_ips: " + v + " is neither an IP nor a CIDR")
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return nets, nil
}

// Middleware resolves the identity the proxy asserted, or refuses the request.
//
// A missing header is a misconfiguration, not an anonymous visitor: the only
// way a request arrives without one is that the proxy is not in front of this
// server, or is not passing what it was asked to. Serving a photo library to
// that request is the one mistake this package must not make, so it is a 401
// with a line saying which header was expected.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.cfg.Auth.Mode == config.AuthModeNone {
			// Headers are not read at all here. Honouring one would let a
			// request choose which account owns the albums it creates, which
			// is a distinction this mode does not otherwise have.
			u, err := a.resolve(r.Context(), Identity{Email: a.cfg.Auth.DefaultEmail})
			if err != nil {
				a.log.Error("resolve the default identity", "err", err)
				http.Error(w, "could not record who you are", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), u)))
			return
		}
		if !a.peerAllowed(r) {
			a.log.Warn("identity headers from an untrusted peer",
				"remote", r.RemoteAddr, "path", r.URL.Path)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		id, ok := a.identify(r)
		if !ok {
			http.Error(w, "no identity on this request: expected the "+
				a.cfg.Auth.HeaderEmail+" header from the authenticating proxy",
				http.StatusUnauthorized)
			return
		}
		u, err := a.resolve(r.Context(), id)
		if err != nil {
			a.log.Error("resolve identity", "email", id.Email, "err", err)
			http.Error(w, "could not record who you are", http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), u)))
	})
}

func (a *Auth) peerAllowed(r *http.Request) bool {
	if len(a.trusted) == 0 {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, n := range a.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// identify reads the asserted identity out of the request headers.
//
// The email is what the catalog keys on and what admins.emails is matched
// against. A proxy that has a username but no email for someone still gets
// them in: the username stands in, so a tinyauth instance configured without
// addresses is usable rather than locked out.
func (a *Auth) identify(r *http.Request) (Identity, bool) {
	email := strings.ToLower(strings.TrimSpace(r.Header.Get(a.cfg.Auth.HeaderEmail)))
	user := strings.TrimSpace(r.Header.Get(a.cfg.Auth.HeaderUser))
	name := strings.TrimSpace(r.Header.Get(a.cfg.Auth.HeaderName))
	if email == "" {
		email = strings.ToLower(user)
	}
	if email == "" {
		return Identity{}, false
	}
	if name == "" {
		name = user
	}
	return Identity{Email: email, Name: name}, true
}

// resolve turns an asserted identity into the catalog row that owns albums and
// holds the chosen language, creating it the first time someone appears.
func (a *Auth) resolve(ctx context.Context, id Identity) (*Identity, error) {
	a.mu.Lock()
	cached := a.known[id.Email]
	a.mu.Unlock()
	if cached != nil {
		return &Identity{Key: cached.Key, Email: id.Email, Name: id.Name}, nil
	}

	u, err := a.db.UpsertUserByEmail(ctx, id.Email, id.Name)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.known[id.Email] = u
	a.mu.Unlock()
	a.log.Info("first request from an identity", "email", id.Email, "admin", a.cfg.IsAdmin(id.Email))
	return &Identity{Key: u.Key, Email: id.Email, Name: id.Name}, nil
}

func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(identityKey).(*Identity)
	return id, ok && id != nil
}

func WithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey, id)
}

// MeHandler answers who the proxy says this is, whether they are an admin, and
// where to send them to sign out.
func (a *Auth) MeHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// The stored locale is read fresh rather than cached with the row: a
	// change made in one tab should reach the next request in another.
	locale := ""
	if stored, err := a.db.GetUserByEmail(r.Context(), id.Email); err == nil && stored != nil {
		locale = stored.Locale
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		*Identity
		Admin     bool   `json:"admin"`
		Locale    string `json:"locale"`
		LogoutURL string `json:"logout_url,omitempty"`
	}{id, a.cfg.IsAdmin(id.Email), locale, a.cfg.Auth.LogoutURL})
}

// SetLocaleHandler records the reader's interface language.
//
// An empty locale is legal and means "follow the browser", which is how a
// reader undoes a choice rather than having to pick their own language back.
func (a *Auth) SetLocaleHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		Locale string `json:"locale"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if !db.IsSupportedLocale(body.Locale) {
		http.Error(w, "unsupported locale", http.StatusBadRequest)
		return
	}
	if err := a.db.SetUserLocale(r.Context(), id.Key, body.Locale); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"locale": body.Locale})
}
