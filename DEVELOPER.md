# Developing Memries

How to build, run and test Memries from source, and how the code is laid out.
For what Memries does and how to install it, see [README.md](README.md).

The design decisions live in [docs/adr/](docs/adr/), one file per decision.
[CONTEXT-MAP.md](CONTEXT-MAP.md) has a table of all of them plus a map of the
code. Read the relevant ADR before you change behaviour. If your change
contradicts it, rewrite the ADR in the same change.

## Stack

- pnpm + Turborepo workspace under `apps/`: `@memries/frontend`,
  `@memries/backend`, `@memries/e2e`, `@memries/scripts`
- Backend: Go 1.26 (`github.com/memries/memries`): chi, `database/sql`
  (SQLite default, PostgreSQL optional), libvips through cgo for HEIC, ffmpeg
  for video
- Frontend: React 18, Vite, Tailwind, TanStack Query, virtua
- Android: Kotlin + Gradle in `apps/android/`, outside the pnpm graph
- Local stack: Docker Compose with Caddy in front

## Prerequisites

- Docker with Compose v2. That is enough for `make up` and every `make build-*`.
- For host builds and tests: Node 22, Go 1.26 and pnpm **9.15.9** (pinned in
  `package.json`). `make install-requirements` installs Node and Go and
  enables the Corepack pnpm pin on macOS and Linux. It does not install Docker
  or the workspace dependencies.

To install pnpm by hand:

```bash
curl -fsSL https://get.pnpm.io/install.sh | env PNPM_VERSION=9.15.9 sh -
# or, with Node 22 on PATH:
corepack enable && corepack prepare pnpm@9.15.9 --activate
```

Then run `pnpm install`. **Never use `npm` in this repo.** An x64 pnpm with an
arm64 Node installs the wrong rollup binary.

## Repository layout

```
apps/backend/        Go server + indexer CLI (@memries/backend)
  cmd/server         HTTP API
  cmd/indexer        indexer, run as a child of the server or by hand
  internal/
    config           memries.yaml loader
    storage          Storage interface: local disk and WebDAV
    db               SQL store, models, queries, embedded migrations
    exif             EXIF extraction
    fingerprint      second hash of what a file shows, for duplicates
    sources          folder registry, credential sealing
    video            ffmpeg probe and poster frames
    thumb            thumbnail generation (256 / 512 / 1024)
    index            walker/indexer pipeline + HTTP job coordinator
    upload           resumable chunked uploads
    library          date edits and trash
    auth             reads the identity the proxy asserted, nothing else
    api              chi routes
apps/frontend/       React + Vite + Tailwind (@memries/frontend)
apps/android/        Android sync app (Kotlin, Gradle)
apps/e2e/            Playwright BDD suite on its own Compose project
apps/scripts/        build, catalog and install scripts (.mjs + .sh wrapper)
packaging/           Debian, macOS and Windows package files, web server configs
deploy/caddy/        Caddyfile for the Compose stack
docs/adr/            design decisions
data/                photos, thumbnails and catalog for the Compose stack (gitignored)
```

## Running locally

### With Compose

Follow the README's [Docker Compose quick start](README.md#try-it-with-docker-compose),
or use the Makefile:

```bash
make up         # docker compose up -d --build
make down
make help       # every target
```

| Service | Host port | Notes |
|---|---|---|
| caddy | `:80` | `/api/*` and `/auth/*` → backend, `/` → frontend |
| backend | `127.0.0.1:8080` | Go API. Owns the catalog in `/data/db` |
| frontend | `127.0.0.1:5173` | nginx serving the built SPA |

There is no database container, because the catalog is a file
([0014](docs/adr/0014-pluggable-sql-store.md)).

### Backend on the host

```bash
docker compose up -d caddy frontend

cd apps/backend
cat > dev.yaml <<'EOF'
server:
  public_url: http://localhost
  session_key: "paste openssl rand -base64 32 here"
database:
  dsn: ../../data/db/memries.db
library:
  roots:
    - ../../data/photos
  cache: ../../data/cache
auth:
  mode: none            # loopback dev server, no proxy: everyone is this admin
  default_email: admin@example.com
admins:
  emails: [admin@example.com]
EOF
go run ./cmd/server --config dev.yaml
```

Run the frontend dev server in another shell:

```bash
pnpm --filter @memries/frontend dev
```

The server finds its configuration at `--config`, then `$MEMRIES_CONFIG`, then
`./memries.yaml`, then `/etc/memries/config.yaml`
([0028](docs/adr/0028-yaml-configuration.md)).

### Indexer CLI

Scanning normally starts from **Scan now** in the UI. The CLI does the same
thing and is idempotent: unchanged files are skipped unless you pass `-force`.

```bash
docker compose exec backend memries-indexer              # every folder
docker compose exec backend memries-indexer -source 123  # one folder id
```

### Resetting the catalog

```bash
make db-clear     # delete the SQLite catalog and restart the API
make down-wipe    # also delete Compose volumes
```

Neither command touches `./data/photos` or `./data/cache`, because those are
bind mounts. After `db-clear` nothing re-indexes on its own: press
**Scan now**.

## Checks

Run these before you send a change.

```bash
# Go, from apps/backend (prefix PATH with ~/.local/go/bin if gofmt is missing)
gofmt -l . && go vet ./... && go test ./...
go test -race ./internal/index/
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/...

# Frontend, from apps/frontend
pnpm exec tsc --noEmit && pnpm exec vitest run
pnpm exec eslint src && pnpm exec prettier --check "src/**/*.{ts,tsx}"

# Android, from apps/android (needs a JDK and the Android SDK, or use make build-apk)
./gradlew testDebugUnitTest lintDebug

# e2e package, from apps/e2e
pnpm exec eslint . && node --test scripts/*.test.mjs
```

From the repo root, `pnpm build` and `pnpm test` run the Turbo graph (frontend,
backend, scripts; not Playwright).

`-race` only runs on `internal/index` because that is the only package with
goroutines. Some of its tests only fail under `-race`.

You cannot check the `-tags vips` build on the host without libvips.
`make build-pi` compiles it in a container and runs the vips-only tests there.

### End-to-end tests

The Playwright BDD suite runs against its own Compose project, `memries-e2e`
on port 18080, not the stack on `:80`. It takes about twenty minutes.

```bash
pnpm --filter @memries/e2e exec playwright install chromium
make e2e          # build, start and run every feature under apps/e2e/features
make e2e-down     # stop, keep state
make e2e-wipe     # stop and delete .work/ for a clean slate
```

If the whole suite fails on missing photos, check that the fixture Folder was
registered ([apps/e2e/scripts/source.mjs](apps/e2e/scripts/source.mjs)) before
you look at the frontend. See [apps/e2e/README.md](apps/e2e/README.md) for more.

## Building for release

```bash
make build-pi     # dist/pi/memries-server, dist/pi/memries-indexer (arm64)
make build-deb    # frontend + build-pi + dist/deb/memries_<version>_arm64.deb
                  # VERSION=0.1.1 to bump the package version
make build-desktop  # dist/desktop/, the macOS or Windows archive for this machine
make build-apk    # dist/apk/, Android app; KEYSTORE=dir to sign
```

Both binaries are cgo with `-tags vips`, dynamically linked against libvips
([0025](docs/adr/0025-heic-and-the-cgo-build.md)). HEIC needs a native
decoder: pure Go took 4.6–24.7 s per 12 MP frame on a Cortex-A53, against about
0.8 s with libvips. The server needs it too, because it runs scans itself.

They are built in a `debian:trixie` container, so glibc and the libvips
version match the box. **Build on the same Debian release as the box.** A
binary built on a newer release links a newer glibc and will not run there.
`build-pi --help` lists the options. On the box itself you can also run
`apt install libvips-dev` and then `go build -tags vips ./cmd/server ./cmd/indexer`.

The `.deb` layout is described in [0030](docs/adr/0030-debian-package.md).

`make build-desktop` needs `brew install vips pkgconf` on macOS. If libarchive
is not found, prefix it with
`PKG_CONFIG_PATH="$(brew --prefix libarchive)/lib/pkgconfig"`. On Windows, run
`apps/scripts/build-desktop` from an MSYS2 UCRT64 shell with the packages the
workflow installs.

### Releases

[.github/workflows/packages.yml](.github/workflows/packages.yml) runs the
checks and builds the amd64 and arm64 `.deb`s, the macOS archive and the
Windows zip on every push to `main` and every pull request. Each package has to
scan a JPEG and a HEIC before it is kept
([0037](docs/adr/0037-packages-from-ci.md)). Download them from the run's
page, or publish a release:

```bash
git tag v0.2.0 && git push origin v0.2.0
```

## How it works

### Requests

Every request passes through a reverse proxy (Caddy in Compose, nginx or
Apache on a box). The SPA calls `/api` with relative paths, so the interface
and the API must share an origin. There are no sign-in routes. With
`auth.mode: proxy`, every `/api/*` request carries the email the proxy asserted
in `Remote-Email` ([0032](docs/adr/0032-identity-from-a-forward-auth-proxy.md)).

The main routes:

- `GET /api/photos`: cursor page (`limit`, `cursor` → `next_cursor`;
  optional `year`, `favorite`, `q`). Sorted `(taken_at DESC, key DESC)`.
  Default limit 200, max 500.
- `GET /api/photos/summary`: sampled photos per month per year, for year view
  ([0031](docs/adr/0031-year-view-is-a-summary.md))
- `GET /api/timeline`: month histogram for the scrubber
  ([0017](docs/adr/0017-date-scrubber.md))
- `PUT /api/photos/{id}/favorite`
- `/api/albums`, `/api/albums/{id}`, `/api/albums/{id}/photos`
- `POST /api/index`, `POST /api/index/stop`, `GET /api/index/status`,
  `GET /api/index/failures`: scanning, admin-only
  ([0004](docs/adr/0004-cursor-paginated-photos.md),
  [0023](docs/adr/0023-scan-progress.md))
- `/api/uploads`: resumable upload protocol
  ([0033](docs/adr/0033-photo-upload.md))

[apps/backend/internal/api/api.go](apps/backend/internal/api/api.go) has the
full list.

### Data model

The catalog is one SQLite file by default, or PostgreSQL with
`database.driver: postgres`. Migrations live in
`apps/backend/internal/db/migrations/`. They are embedded in the binary and
applied at start-up. **They are append-only: a schema change is a new file,
never an edit to an old one.** Copy the catalog before an upgrade, because a
newer catalog will not open in an older build.

- `photos`: `key` (stable identity), `hash` (sha256, unique), `taken_at`,
  `taken_at_local`, storage, dimensions, EXIF and thumbnail columns. No
  owner: the library is server-wide ([0020](docs/adr/0020-server-wide-library.md)).
- `users`: keyed by sha1(email). Holds name, role and language. No password.
- `favorites`: `(user_key, photo_key)`.
- `albums`, `album_photos`: albums are owned per user.
- `sources`: admin-managed folders, with encrypted credentials.
- `index_runs`, `index_failures`: the last scan and what it could not read.

Timestamps are unix microseconds in `BIGINT`.

### Indexing

A scan walks every Source. Storage paths are `<source id>/<path inside the
folder>`. A file with the same size and mtime as last time is skipped without
being read. A file that changes in place keeps its photo id, so favorites and
albums survive ([0005](docs/adr/0005-capture-time-stable-identity.md)).

Capture time is taken from the first of these that exists:

1. EXIF `DateTimeOriginal` (then digitized, then `DateTime`)
2. Filesystem birth time
3. Modification time

Both the UTC instant and the original local wall clock are stored, and the
timeline groups photos by the local time.

Video goes through ffmpeg: metadata, plus a poster frame that enters the normal
thumbnail ladder. Originals stream with byte ranges and are never transcoded
([0029](docs/adr/0029-video.md)). Without ffmpeg the server logs one warning
and skips video.

## Conventions

- New behaviour and its tests go at the seams: `internal/api`,
  `internal/auth`, `internal/storage`, `internal/db`. Tests sit next to the
  code (`*_test.go`, `*.test.tsx`).
- Scripts live in `apps/scripts/<name>/` as a unit-tested `.mjs` with a `.sh`
  wrapper.
- `memries.yaml` and `data/` are never committed.
