# Memries — Agent Guide

## This workspace

This repository is Memries only. Work inside this folder. Do not open, edit, or depend on parent directories, sibling apps, or paths outside this repo (including external phased-plan notes). Human onboarding lives in [README.md](README.md); this file is for agents.

## Before changing code

1. Read this file and [CONTEXT-MAP.md](CONTEXT-MAP.md).
2. Find the decision that governs what you are about to change in
   [docs/adr/](docs/adr/). Its table of contents is the decisions table in
   CONTEXT-MAP.md. If your change contradicts one, revise that ADR in the same
   change — an ADR that no longer describes the product is rewritten or
   deleted, not annotated with its own history.
3. Then implement.

## Product / Phase 1

Lightweight photo manager: date-scroll timeline, zoomed by year / month / week ([0019](docs/adr/0019-pointer-driven-timeline-zoom.md)).

In scope:

- Timeline browse (virtual scroll, lightbox)
- Identity from a forward-auth proxy, or nobody at all; no sign-in here ([0032](docs/adr/0032-identity-from-a-forward-auth-proxy.md))
- Indexer CLI (EXIF, sha256 dedup, 256 / 512 / 1024 thumbs; ffmpeg for video)
- Admin-managed Sources, server-wide: a local path or WebDAV ([0013](docs/adr/0013-admin-managed-sources.md), [0020](docs/adr/0020-server-wide-library.md))
- One shared library; favorites and Albums stay per reader ([0020](docs/adr/0020-server-wide-library.md))

- Video: indexed, poster frame, played as-is, nothing transcoded ([0029](docs/adr/0029-video.md))
- Upload by any reader into the one Folder flagged `accept_uploads` ([0033](docs/adr/0033-photo-upload.md))
- Android sync app in `apps/android/` (Kotlin, Gradle, outside the pnpm graph): new camera-roll media over the resumable upload protocol ([0034](docs/adr/0034-android-sync-app.md))
- Admin corrects a capture date (written into the file) and deletes photos to a 60-day trash ([0035](docs/adr/0035-admin-edits-date-and-deletes.md))

Out of scope unless the user asks: S3 storage, WebSockets, sharing graph, Piwigo import.

## Stack

- pnpm + Turborepo workspace under `apps/` (`@memries/frontend`, `@memries/backend`, `@memries/e2e`, `@memries/scripts`)
- Go 1.26 module `github.com/memries/memries` — chi, `database/sql` (SQLite default, PostgreSQL optional), gorilla sessions, argon2id, imaging
- React 18 + Vite + Tailwind + TanStack Query + virtua
- SQLite (or PostgreSQL), Caddy, Docker Compose

## Non-negotiables

- Do not leave this repository.
- Do not deploy infrastructure or mutate remote environments. Do not run Compose against a remote host.
- Do not commit `memries.yaml` or `data/`. Do not put secrets in docs.
- Commit only when the user asks.
- Ignore README pointers that leave this folder.

## How to run

Follow the README quick start (Compose + `memries.yaml`, the server's one configuration file — [0028](docs/adr/0028-yaml-configuration.md)). Host Turbo builds need `make install-requirements` then `pnpm install`. Initial index:

```bash
docker compose exec backend memries-indexer
```

There is no sign-in. `auth.mode` is required and has no default: `none` runs with no authentication and makes everyone the same admin, `proxy` takes the email from a forward-auth proxy's header ([0032](docs/adr/0032-identity-from-a-forward-auth-proxy.md), [docs/tinyauth.md](docs/tinyauth.md)). Troubleshooting and host ports are in the README.

## Seams

Public seams for new behavior and tests:

- HTTP: [apps/backend/internal/api](apps/backend/internal/api/api.go) and [apps/backend/internal/auth](apps/backend/internal/auth/auth.go)
- Storage: [apps/backend/internal/storage](apps/backend/internal/storage/storage.go)
- Schema and queries: [apps/backend/internal/db](apps/backend/internal/db/store.go)

New tests belong next to those seams (`*_test.go` / frontend tests), not inside UI widgets.

## Checks

Run these directly. There is no skill to invoke for them.

```bash
# Go — from apps/backend
gofmt -l . && go vet ./... && go test ./...
go test -race ./internal/index/   # the one package that runs goroutines
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/...   # the Pi is the target
# The -tags vips build is cgo and cannot be checked on the host without
# libvips. It is what Compose and the box run, server included, because the
# server indexes in-process. `make build-pi` compiles both binaries in a
# debian:trixie container, where the vips-only tests also run
# ([0025](docs/adr/0025-heic-and-the-cgo-build.md)).
#
# `-race` is scoped to `internal/index` rather than `./...` because that is
# where the concurrency is — four index workers and the Coordinator's status
# goroutine — and it costs under two seconds there against about fifty for
# the whole module, nearly all of it `internal/thumb`. Some of its tests
# only fail under `-race`, so dropping the flag makes them pass and prove
# nothing.

# Frontend — from apps/frontend
pnpm exec tsc --noEmit && pnpm exec vitest run
pnpm exec eslint src && pnpm exec prettier --check "src/**/*.{ts,tsx}"

# Android — from apps/android (host JDK + Android SDK; else `make build-apk`,
# which runs the same tests in a container)
./gradlew testDebugUnitTest lintDebug

# e2e package — from apps/e2e
pnpm exec eslint . && node --test scripts/*.test.mjs
```

`gofmt` is not on the default PATH here; prefix Go commands with
`export PATH="$HOME/.local/go/bin:$PATH"`.

Never run `npm` in this repo — an x64 pnpm with an arm64 node installs the
wrong rollup binary. Use `pnpm`.

### The Playwright suite

`make e2e` builds and runs the whole Compose stack, takes about twenty minutes,
and is **not** part of a normal change. Ask before running it. Both profiles are
headless and serial ([0012](docs/adr/0012-e2e-one-suite-two-profiles.md)); do not
run `test:headed` unless asked for by name.

If the whole suite fails on missing photos, check the Folder before the
frontend. Stack up registers `/data/photos` as a Folder and waits for its first
scan ([apps/e2e/scripts/source.mjs](apps/e2e/scripts/source.mjs)); with no
Folder row the indexer walks nothing and still reports `complete`, so an empty
library looks like seventy UI failures.

A schema change is a new migration file, never an edit to a shipped one
([0014](docs/adr/0014-pluggable-sql-store.md)); the suite's catalog upgrades
on the next stack up like any other. `make e2e-wipe` (stops the stack, deletes
`.work/`) is for a clean slate, not for schema changes. `pnpm stack:down` and
a plain `compose down -v` both keep the catalog, because it is a bind mount.

## Scripts

New or edited scripts live in `apps/scripts/<name>/` as a unit-tested Node
`.mjs` plus Unix and PowerShell wrappers.

## A note on `.cursor/`

`.cursor/skills/` and `.cursor/rules/` came from a colleague working in
Cursor. They are not visible to Claude Code and cannot be invoked from it —
the lint and format ones wrap exactly the commands above. Treat them as
another tool's configuration, not as instructions to follow.
