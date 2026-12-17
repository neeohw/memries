# ADR 0037 — Packages for every platform, built by GitHub Actions

- Status: accepted
- Date: 2026-12-17
- Code: `.github/workflows/packages.yml`, `apps/scripts/build-desktop`,
  `apps/scripts/smoke-package`, `packaging/desktop`, `indexerFile` in
  `internal/index/exec.go`
- Amends: [0011](0011-turborepo-pnpm-workspace.md) (there was no CI),
  [0030](0030-debian-package.md) (the `.deb` was the only package)

## Context

The only package was an arm64 `.deb` built by hand on a machine with Docker.
Anyone else had to build from source, and macOS and Windows had nothing.

## Decision

### Four packages, each built on its own kind of machine

| Package | Runner | libvips comes from |
|---|---|---|
| `memries_<v>_amd64.deb` | `ubuntu-24.04` | Debian, as a dependency |
| `memries_<v>_arm64.deb` (aarch64) | `ubuntu-24.04-arm` | Debian, as a dependency |
| `memries_<v>_macos_arm64.tar.gz` | `macos-15` | Homebrew, installed by the reader |
| `memries_<v>_windows_amd64.zip` | `windows-2025` | MSYS2, bundled |

HEIC needs the cgo build ([0025](0025-heic-and-the-cgo-build.md)) and cgo does
not cross-compile without a sysroot, so each package is built natively. A
pure Go build for macOS and Windows would have been one command and would
have failed on every iPhone photo.

The `.deb`s come from the same `build-pi` and `build-deb` scripts as before,
inside the same `debian:trixie` container. The runner's own Ubuntu does not
matter.

### Windows carries its libraries, and the layout is libvips'

Windows has no package manager to depend on, so `build-desktop` copies every
DLL the binaries import, directly or not. HEIC is not among those imports: in
MSYS2 it is a module libvips loads by itself, from `lib/vips-modules-*` next
to the `bin` its DLL is in. So the module is copied by name, its own imports
are followed too, and the binaries live in `bin/`. The licenses of the
bundled packages go in `licenses/`.

The server looks for the indexer beside itself with a stat, not a `PATH`
search, so on Windows it has to ask for `memries-indexer.exe`
([0004](0004-cursor-paginated-photos.md)).

### The desktop archives still need a web server, so they bring its config

The server does not serve the interface ([0030](0030-debian-package.md)).
The archives hold a Caddyfile and a start script that runs Caddy and the
server together. On the first start the script writes `memries.yaml` with a
random session key and the reader's Pictures folder, as `postinst` does on
Debian.

They ship `auth.mode: none`, because one person on their own computer has no
proxy. That is only right on loopback, so the server and Caddy both listen on
`127.0.0.1`, and Caddy answers only to `localhost` and `127.0.0.1`: another
site cannot reach the library by pointing its own name at this computer.

### A package is published only after it has scanned a library

A build that links proves little. `smoke-package` starts the packaged server
on a library of one JPEG and one HEIC, scans it and fetches both thumbnails.
It runs against the installed `.deb` in a clean Debian container, and against
the unpacked archive on macOS and Windows. On Windows `PATH` is first cut down
to the system folders, so a DLL missing from the package cannot be found in a
toolchain on the runner.

### A tag is a release

Pushes to `main`, pull requests and manual runs leave the packages as workflow
artifacts, versioned `0.1.0~dev.<run>.g<commit>`; `~` sorts before the release
in Debian's ordering. Pushing a tag `vX.Y.Z` also creates a GitHub release
with the four packages and `SHA256SUMS`, once every package and the checks
have passed.

Actions are pinned to commits, because a tag in someone else's repository can
be moved.

## Consequences

- **Nothing is signed.** macOS quarantines the download and Windows warns;
  each README says how to allow it. Signing needs paid certificates.
- **The macOS archive follows Homebrew.** It links the libvips Homebrew has
  when it is built. A major libvips change there needs a new build.
- **MSYS2 is a rolling release**, so two Windows builds may bundle different
  library versions. Some, such as x265, are GPL and come along because
  libheif imports them.
- No Intel macOS and no Windows on ARM. The Android app is not built here
  ([0034](0034-android-sync-app.md)), and neither is the Playwright suite run.
- The Go version is now named in a fourth place, the workflow's `GO_VERSION`.
