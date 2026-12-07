package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/memries/memries/internal/api"
	"github.com/memries/memries/internal/auth"
	"github.com/memries/memries/internal/config"
	"github.com/memries/memries/internal/db"
	"github.com/memries/memries/internal/index"
	"github.com/memries/memries/internal/library"
	"github.com/memries/memries/internal/sources"
	"github.com/memries/memries/internal/storage"
	"github.com/memries/memries/internal/thumb"
	"github.com/memries/memries/internal/upload"
	"github.com/memries/memries/internal/video"
)

func main() {
	configPath := flag.String("config", "", "path to memries.yaml (default: $MEMRIES_CONFIG, ./memries.yaml, /etc/memries/config.yaml)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	path := config.Find(*configPath)
	cfg, err := config.Load(path)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	log.Info("configuration", "file", cfg.Path)
	if config.WorldReadable(path) {
		// It holds the session key and the bootstrap password. A warning
		// rather than a refusal: a bind-mounted file is routinely 0644 and
		// the server still has to start.
		log.Warn("configuration file is readable by everyone", "file", path, "want", "chmod 640")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	store, err := storage.New(cfg)
	if err != nil {
		log.Error("storage", "err", err)
		os.Exit(1)
	}
	dbc, err := db.Connect(ctx, cfg)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	tg, err := thumb.NewGenerator(cfg.Library.Cache)
	if err != nil {
		log.Error("thumb", "err", err)
		os.Exit(1)
	}
	a, err := auth.New(cfg, dbc, log)
	if err != nil {
		log.Error("auth", "err", err)
		os.Exit(1)
	}
	switch cfg.Auth.Mode {
	case config.AuthModeNone:
		// Said on every start, at warning level, however the box is reached.
		// It is what the operator asked for and it is also the one setting
		// that gives a stranger the whole library, so it does not get to be
		// quiet about it (ADR 0032).
		log.Warn("running with no authentication: everyone who can reach this server is "+
			cfg.Auth.DefaultEmail+" and is an admin",
			"addr", cfg.Server.Addr, "loopback_only", loopbackOnly(cfg.Server.Addr))
	default:
		log.Info("identity comes from the authenticating proxy",
			"header", cfg.Auth.HeaderEmail, "trusted_peers", len(cfg.Auth.TrustedProxyIPs),
			"admins", len(cfg.Admins.Emails))
		if len(cfg.Auth.TrustedProxyIPs) == 0 && !loopbackOnly(cfg.Server.Addr) {
			// Not a refusal: a container listening on 0.0.0.0 whose only
			// neighbour is the proxy is the normal deployment. But it is the
			// one arrangement where a wrong answer is silent, so it is said
			// out loud on every start (ADR 0032).
			log.Warn("listening beyond loopback with no trusted_proxy_ips set: anything that can "+
				"reach this address can claim to be anyone, so make sure only the proxy can",
				"addr", cfg.Server.Addr)
		}
	}
	// Said once, at startup, rather than once per clip during a scan: a
	// library with no video runs fine without ffmpeg, so this is a warning
	// and not a refusal (ADR 0029).
	if err := video.Available(); err != nil {
		log.Warn("video will be skipped", "err", err)
	}
	sealer, err := sources.NewSealer(cfg.Server.SessionKey)
	if err != nil {
		log.Error("sources", "err", err)
		os.Exit(1)
	}
	reg := &sources.Registry{Repo: dbc, Sealer: sealer, Roots: cfg.Library.Roots, Log: log}
	// An index run happens in a child process, not in here: rendering
	// thumbnails inside the API means four concurrent 12MP decodes on 1.9GB
	// with no swap, and a crash in cgo took the server with it (ADR 0004).
	// This Indexer stays for the per-prefix media counts the status heuristic
	// reads, which only walk directory entries.
	runner := &index.ExecRunner{Config: path, Log: log}
	coord := index.NewCoordinator(ctx, runner, dbc, dbc, log).WithScopes(reg)
	if err := coord.Reconcile(ctx); err != nil {
		log.Error("index reconcile", "err", err)
		os.Exit(1)
	}
	uploads := &upload.Service{Folders: reg, Catalog: dbc, Indexer: runner, Log: log}
	// Deleting, restoring and re-dating write originals, then index the one
	// file through the queue uploads use (ADR 0035).
	exiftool, err := exec.LookPath("exiftool")
	if err != nil {
		log.Warn("dates cannot be corrected without exiftool", "err", err)
		exiftool = ""
	}
	edits := &library.Service{
		Catalog: dbc, Files: reg, Index: uploads.IndexFile,
		ThumbRoot: tg.Root(), Exiftool: exiftool, Log: log,
	}
	go edits.RunJanitor(ctx)
	// An upload that says where it was taken replaces an uploaded copy that
	// showed the same and did not; the copy goes to the deleted items
	// (ADR 0036).
	uploads.Retire = func(ctx context.Context, key string) error {
		if _, refused := edits.Delete(ctx, []string{key}); len(refused) > 0 {
			return errors.New(refused[0].Reason)
		}
		return nil
	}
	apiH := &api.API{
		DB:          dbc,
		Store:       store,
		SourceStore: reg,
		Thumb:       tg,
		Index:       coord,
		Sources:     reg,
		Rescan:      coord,
		// An upload is indexed by the same child a scan uses: the server
		// never decodes an image itself (ADR 0004, ADR 0033).
		Uploads:     uploads,
		Edits:       edits,
		SourceRoots: cfg.Library.Roots,
		IsAdmin:     cfg.IsAdmin,
		E2E:         cfg.Server.E2E,
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// No middleware.RealIP. It rewrites RemoteAddr from X-Real-IP or
	// X-Forwarded-For, and auth.trusted_proxy_ips is checked against
	// RemoteAddr: behind nginx every request then looked like the browser and
	// was refused, and a client reaching this port directly could name the
	// proxy's address in a header and pass. The connection's peer is the only
	// address worth trusting; the client's is in the web server's own log.
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	// Every request is bounded at 30s, except a folder dry run and an
	// upload. A dry run walks a filesystem an admin typed — minutes of round
	// trips on a network share — and carries its own longer bound, answering
	// with the partial tree it has when the bound fires (ADR 0027). An upload
	// is bounded by its size: up to two gigabytes over whatever link the
	// reader has, then the indexer (ADR 0033). Capping either here would
	// replace its answer with a 504.
	r.Use(exceptLongRequests(middleware.Timeout(30 * time.Second)))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{cfg.Server.PublicURL, "http://localhost:5173"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		AllowCredentials: true,
	}))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	// No sign-in and no sign-out: the proxy in front did both before this
	// server saw the request (ADR 0032).
	r.Route("/api", func(r chi.Router) {
		r.Use(a.Middleware)
		r.Get("/me", a.MeHandler)
		r.Put("/me/locale", a.SetLocaleHandler)
		apiH.Routes(r)
	})

	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info("starting", "addr", cfg.Server.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

// loopbackOnly reports whether addr can only be reached from this machine.
//
// A bare port or 0.0.0.0 is every interface, which is fine behind a proxy and
// wrong without one — the difference is what the warning above exists for.
func loopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// exceptLongRequests applies mw to every request but a folder dry run, which
// bounds itself (api.IsDryRun), and an upload (api.IsUpload). The request
// context is otherwise untouched, so either is still cancelled when the
// browser goes away.
func exceptLongRequests(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		bounded := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if api.IsDryRun(r) || api.IsUpload(r) || api.IsEdit(r) {
				next.ServeHTTP(w, r)
				return
			}
			bounded.ServeHTTP(w, r)
		})
	}
}
