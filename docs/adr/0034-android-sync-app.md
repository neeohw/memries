# ADR 0034 — Android sync app

- Status: accepted — not built
- Date: 2026-12-04
- Builds on: [0033](0033-photo-upload.md) (resumable upload)

## Context

A phone's photos should reach the library without anyone opening a browser.
The web app cannot do that: Android freezes a background tab and kills it
when memory runs short, and over plain HTTP — how the box is reached — none
of the browser's background machinery (service workers, Background Fetch,
wake lock) is available. [0033](0033-photo-upload.md) made a browser upload
survive being cut off; it cannot make one run while nobody is looking.

A native app can. Android's WorkManager runs work in the background under
constraints (Wi-Fi, charging) and across reboots, and MediaStore says what is
new on the phone. The server side already exists: the resumable upload
protocol is what a sync client needs — begin, chunks, resume from the
server's offset, files dated and indexed on arrival.

## Decision

### Stack and place

Native Kotlin with Jetpack (WorkManager, Room, MediaStore), Android only, in
`apps/android/` as a Gradle project. It stays outside the pnpm and Turbo
graph: nothing in it is JavaScript, and Gradle is its own build. One APK
built in a container by `make build-apk`, the way `make build-pi` builds the
box's binaries, so the host needs no Android SDK. Sideloaded, not on Play.
The signing key lives outside the repository.

### Reaching the box: the browser's address, through tinyauth

The app talks to the same URL the browser uses, through the same web server
and the same forward-auth proxy. Memries does not learn a second way to know
who is asking: tinyauth decides, and Memries reads its header
([0032](0032-identity-from-a-forward-auth-proxy.md)).

- **Signing in is tinyauth's own page.** The reader's account uses TOTP or
  OAuth, for which tinyauth refuses basic auth, so the app cannot hold a
  password and send it. Instead "Sign in" opens the Memries address in a
  WebView; the web server sends it to tinyauth's login page as it would a
  browser, the reader signs in there — TOTP, OAuth, whatever tinyauth asks
  for — and lands back on Memries. The app then takes the session cookie
  from the WebView's cookie store and sends it on its own requests. The
  app never sees a password or a code.
- **A session ends; the app says so.** Requests do not follow redirects. A
  401, or a redirect towards the login page, means the cookie expired or was
  revoked: sync stops, and a notification asks the reader to sign in again.
  Nothing is retried with stale credentials. How long a sync runs unattended
  is therefore tinyauth's session lifetime, which is tinyauth's setting
  (`SESSION_EXPIRY`); the default of a day would mean signing in daily, so the
  box's tinyauth wants a longer one.
- **Plain HTTP.** The address is typed in, so it cannot be listed in a
  network security config, and Android refuses cleartext by default since
  API 28. The app allows cleartext and says on its settings screen when the
  address is `http://` that the session cookie and the photos cross the
  network unencrypted — the same exposure the browser already has.

### What is synced

Photos and videos in the folders the reader picks from MediaStore — Camera
by default — that the indexer accepts (`index.IsMedia`'s list), **from the
moment sync is switched on**. The phone's history is sent only when the
reader asks for it, once, from the settings screen.

### Skipping what the library has

Before sending a file the phone hashes it and asks the server which hashes it
already holds — a new `POST /api/uploads/known` taking a batch of SHA-256s.
A two-gigabyte video already in the library then costs one read on the phone
instead of two gigabytes of upstream. The server still checks on arrival,
so this is a saving, not the guard.

### Transport

The resumable protocol, unchanged: 4 MiB chunks, resume from the server's
offset, the upload id kept in the app's own database so a reboot mid-video
continues it. Uploads are filed under `upload/YYYY/MM/DD/` like any other.

**Synced files join no Album.** A run every fifteen minutes would otherwise
keep emptying the reader's *Last upload*; synced photos appear on the
timeline only. The begin request says it is a sync (`"album": false`), and
the server skips the Album for it.

### When it runs

Periodic WorkManager work, every 15 minutes (Android's floor), plus a trigger
when MediaStore reports new media. Wi-Fi only by default. A long upload runs
as a foreground worker with a progress notification, which Android requires
for work it would otherwise stop.

### Never deletes

The app never deletes anything on the phone or on the server. Freeing space on
the phone is out of scope.

## Consequences

- A new toolchain — JDK, Gradle, the Android SDK — lives in a container image
  for `make build-apk`, and its unit tests join the checks in AGENTS.md.
- The server gains `POST /api/uploads/known` and the `album` flag on begin.
- Background sync lasts as long as a tinyauth session; the box's tinyauth
  needs a session lifetime measured in weeks for sync to be unattended.
