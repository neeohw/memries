// Package config reads the server's settings from one YAML file.
//
// There is no environment-variable layer. A setting has exactly one home, so
// "where does this value come from" never has two answers, and a running
// server can be explained by one file that can be read, diffed and backed up
// (ADR 0028).
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultPath is where the server looks when nothing says otherwise.
const DefaultPath = "/etc/memries/config.yaml"

// LocalPath is tried before DefaultPath, so a checkout runs from its own
// directory without touching /etc.
const LocalPath = "memries.yaml"

// EnvPath names the file. It is the one environment variable left: a process
// has to be told where its configuration lives, and that is not itself a
// setting.
const EnvPath = "MEMRIES_CONFIG"

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Library  Library  `yaml:"library"`
	Auth     Auth     `yaml:"auth"`
	Admins   Admins   `yaml:"admins"`
	Storage  Storage  `yaml:"storage"`

	// Path is the file this was read from, for log lines and error messages
	// that would otherwise leave a reader guessing which file is in force.
	Path string `yaml:"-"`
}

type Server struct {
	Addr string `yaml:"addr"`
	// PublicURL is the origin browsers reach this server on. It is the CORS
	// allow-list, so a wrong value shows up as a blank page, not a warning.
	PublicURL string `yaml:"public_url"`
	// SessionKey derives the key that seals folder passwords: 32 bytes,
	// base64. It no longer signs a session — there is none — but rotating it
	// still means re-entering every folder password (ADR 0013).
	SessionKey string `yaml:"session_key"`
	// E2E relaxes a check for the Playwright suite. Never set in production.
	E2E bool `yaml:"e2e"`
}

type Database struct {
	// Driver is "sqlite" (the default) or "postgres" (ADR 0014).
	Driver string `yaml:"driver"`
	// DSN is a file path for sqlite, a connection URL for postgres.
	DSN string `yaml:"dsn"`
}

type Library struct {
	// Roots are the directories a local folder may live under. The first is
	// also where the pre-Sources local store reads from.
	Roots []string `yaml:"roots"`
	// Cache is where generated thumbnails are written. Thumbnails are
	// regenerable, so this is a cache directory rather than data. Optional:
	// left out, it follows the platform's cache location (ADR 0028).
	Cache string `yaml:"cache"`
}

// Auth is how the server learns who is asking.
//
// Memries authenticates nobody. A forward-auth proxy in front of it does, and
// passes the result in request headers (ADR 0032). Everything here describes
// that arrangement.
// AuthModeProxy reads the identity from headers a forward-auth proxy set.
// AuthModeNone authenticates nobody at all: every request is the same person,
// and that person is an admin.
const (
	AuthModeProxy = "proxy"
	AuthModeNone  = "none"
)

type Auth struct {
	// Mode is "proxy" or "none". It has no default and the server refuses to
	// start without it.
	//
	// Not a default either way on purpose. Guessing "proxy" would refuse every
	// request on a box that has no proxy, with no clue why; guessing "none"
	// would serve a whole photo library to anything that could reach the port.
	// Which of those a deployment is, is a thing only the deployment knows.
	Mode string `yaml:"mode"`
	// DefaultEmail is who everybody is when Mode is "none". It owns the
	// albums and the chosen language, and it is an admin.
	DefaultEmail string `yaml:"default_email"`
	// TrustedProxy is the old name for Mode: "proxy". Kept so a file written
	// against it still loads, and reported as the setting to replace.
	TrustedProxy bool `yaml:"trusted_proxy"`
	// TrustedProxyIPs optionally restricts which peers may assert an
	// identity, as IPs or CIDRs. Empty means any peer that can reach the
	// server, which is the right answer when only the proxy can.
	TrustedProxyIPs []string `yaml:"trusted_proxy_ips"`
	// HeaderEmail carries the signed-in person's email. It is the identity
	// Memries keys on and what admins.emails is matched against.
	HeaderEmail string `yaml:"header_email"`
	// HeaderUser is the username, used when the proxy has no email to give.
	HeaderUser string `yaml:"header_user"`
	// HeaderName is an optional display name.
	HeaderName string `yaml:"header_name"`
	// LogoutURL is where the Account page's sign-out link goes. Signing out
	// is the proxy's business — there is no session here to end — so this is
	// tinyauth's own logout address, and the link is left out when it is
	// empty rather than offering something that would not work.
	LogoutURL string `yaml:"logout_url"`
}

type Admins struct {
	// Emails may manage folders and start a scan. Lowercased on load, and
	// matched against the email the proxy asserts (ADR 0032).
	Emails []string `yaml:"emails"`
}

// Storage is the originals backend. Local is the only one Phase 1 ships;
// the S3 fields exist because the factory still reads them.
type Storage struct {
	Backend string `yaml:"backend"`
	S3      S3     `yaml:"s3"`
}

type S3 struct {
	Endpoint  string `yaml:"endpoint"`
	Bucket    string `yaml:"bucket"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Region    string `yaml:"region"`
}

// IsAdmin reports whether email may manage folders.
//
// With no authentication there is nobody to tell apart, so the one person
// there is has to be able to add the folder their photos are in (ADR 0032).
func (c *Config) IsAdmin(email string) bool {
	if c.Auth.Mode == AuthModeNone {
		return true
	}
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return false
	}
	for _, a := range c.Admins.Emails {
		if a == e {
			return true
		}
	}
	return false
}

// LocalRoot is the first library root: where the pre-Sources local storage
// backend reads, and the folder an admin's path is relative to by default.
func (c *Config) LocalRoot() string {
	if len(c.Library.Roots) == 0 {
		return ""
	}
	return c.Library.Roots[0]
}

// Find returns the configuration file to read: the path given on the command
// line, then $MEMRIES_CONFIG, then ./memries.yaml, then /etc/memries.
func Find(flagPath string) string {
	if p := strings.TrimSpace(flagPath); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv(EnvPath)); p != "" {
		return p
	}
	if _, err := os.Stat(LocalPath); err == nil {
		return LocalPath
	}
	return DefaultPath
}

// Load reads and validates one file.
//
// Unknown fields are an error rather than a shrug: a misspelled key in a file
// that is the only source of truth would otherwise be silently ignored and
// the default used, which is the failure mode this format exists to avoid.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no configuration file at %s: copy memries.example.yaml and edit it, or pass --config", path)
		}
		return nil, err
	}
	c := &Config{Path: path}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.PublicURL == "" {
		c.Server.PublicURL = "http://localhost"
	}
	if c.Database.Driver == "" {
		c.Database.Driver = "sqlite"
	}
	if c.Storage.Backend == "" {
		c.Storage.Backend = "local"
	}
	if c.Storage.S3.Region == "" {
		c.Storage.S3.Region = "us-east-1"
	}
	// tinyauth's forward-auth names, which Authelia and oauth2-proxy also use
	// (ADR 0032).
	if c.Auth.HeaderEmail == "" {
		c.Auth.HeaderEmail = "Remote-Email"
	}
	if c.Auth.HeaderUser == "" {
		c.Auth.HeaderUser = "Remote-User"
	}
	if c.Auth.HeaderName == "" {
		c.Auth.HeaderName = "Remote-Name"
	}
	if c.Auth.Mode == "" && c.Auth.TrustedProxy {
		c.Auth.Mode = AuthModeProxy
	}
	c.Auth.Mode = strings.ToLower(strings.TrimSpace(c.Auth.Mode))
	if c.Auth.DefaultEmail = strings.ToLower(strings.TrimSpace(c.Auth.DefaultEmail)); c.Auth.DefaultEmail == "" {
		c.Auth.DefaultEmail = "memries@localhost"
	}
	ips := make([]string, 0, len(c.Auth.TrustedProxyIPs))
	for _, v := range c.Auth.TrustedProxyIPs {
		if v = strings.TrimSpace(v); v != "" {
			ips = append(ips, v)
		}
	}
	c.Auth.TrustedProxyIPs = ips
	roots := make([]string, 0, len(c.Library.Roots))
	for _, r := range c.Library.Roots {
		if r = strings.TrimSpace(r); r != "" {
			roots = append(roots, filepath.Clean(r))
		}
	}
	c.Library.Roots = roots

	emails := make([]string, 0, len(c.Admins.Emails))
	for _, e := range c.Admins.Emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			emails = append(emails, e)
		}
	}
	c.Admins.Emails = emails

	if c.Library.Cache = strings.TrimSpace(c.Library.Cache); c.Library.Cache == "" {
		c.Library.Cache = defaultCacheRoot()
	}
	// An absolute cache path, so a service started from / does not scatter a
	// relative directory wherever its working directory happened to be.
	if abs, err := filepath.Abs(c.Library.Cache); err == nil {
		c.Library.Cache = abs
	}
}

func (c *Config) validate() error {
	var missing []string
	if c.Database.DSN == "" {
		missing = append(missing, "database.dsn")
	}
	if c.Server.SessionKey == "" {
		missing = append(missing, "server.session_key")
	}
	if len(c.Library.Roots) == 0 {
		missing = append(missing, "library.roots")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required setting(s): %s", strings.Join(missing, ", "))
	}
	// Refused rather than defaulted either way: see Auth.Mode. The message
	// spells out both answers, because whoever reads it is deciding between
	// them (ADR 0032).
	switch c.Auth.Mode {
	case AuthModeProxy, AuthModeNone:
	case "":
		return errors.New("auth.mode is not set: Memries authenticates nobody itself. " +
			"Set auth.mode: proxy to take the identity from a forward-auth proxy in front of it " +
			"(see docs/tinyauth.md), or auth.mode: none to run with no authentication at all, " +
			"where everyone who can reach the server is the same admin")
	default:
		return fmt.Errorf("auth.mode: %q is not a mode; use %q or %q",
			c.Auth.Mode, AuthModeProxy, AuthModeNone)
	}
	for _, v := range c.Auth.TrustedProxyIPs {
		if _, _, err := net.ParseCIDR(v); err == nil {
			continue
		}
		if net.ParseIP(v) != nil {
			continue
		}
		return fmt.Errorf("auth.trusted_proxy_ips: %q is neither an IP nor a CIDR", v)
	}
	switch c.Database.Driver {
	case "sqlite", "postgres":
	default:
		return fmt.Errorf("database.driver must be sqlite or postgres, not %q", c.Database.Driver)
	}
	return nil
}

// WorldReadable reports whether the file can be read by anyone at all.
//
// It holds the session key and the bootstrap password, so this is worth
// saying out loud. It is a warning and not a refusal: a bind-mounted file in
// a container is routinely 0644 and the server still has to start.
//
// Group access is deliberately not flagged. The Debian package installs the
// config as root:memries 0640, which is how a service account reads a file it
// does not own — the tighter check called that out as a problem on every
// start of a correctly installed system (ADR 0030).
//
// Never reported on Windows: access is an ACL there, and Go makes up mode bits
// that say 0666 for any writable file.
func WorldReadable(path string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().Perm()&0o007 != 0
}

// defaultCacheRoot is where generated thumbnails go when library.cache says
// nothing.
//
// Thumbnails are a regenerable cache — reindexing rebuilds them — so they
// belong under the platform's cache directory rather than in a data
// directory a reader would miss. This is the one place the environment is
// still consulted, and for the same reason $MEMRIES_CONFIG is: the service
// manager is telling the process where its directories are, which is not
// itself a setting.
//
//  1. $CACHE_DIRECTORY, which systemd sets from CacheDirectory=memries. It
//     gives /var/cache/memries for a system unit and ~/.cache/memries under
//     systemd --user, which is the FHS answer in both cases — a system
//     account often has no usable home at all.
//  2. $XDG_CACHE_HOME/memries, for a plain run with the spec honoured.
//  3. ~/.cache/memries, the spec's own default.
//
// A last resort of ./data/cache keeps a checkout runnable on a machine with
// no home directory.
func defaultCacheRoot() string {
	if dir := strings.TrimSpace(os.Getenv("CACHE_DIRECTORY")); dir != "" {
		// systemd may list several directories, colon-separated; the first is
		// the one named first in the unit.
		if first := strings.Split(dir, ":")[0]; first != "" {
			return filepath.Join(first, "thumbs")
		}
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "memries", "thumbs")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".cache", "memries", "thumbs")
	}
	return filepath.Join("data", "cache")
}
