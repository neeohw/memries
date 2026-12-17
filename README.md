# Memries

A lightweight, self-hosted photo and video library for your home server.
Memries indexes the folders you already have and shows them as one timeline
you can scroll by date. It is built to run well on a small ARM board such as a
Raspberry Pi or Orange Pi.

Your files stay where they are. Memries reads them, makes thumbnails, and
keeps a small catalog next to them. It never moves or re-encodes an original.

## Features

**Browsing**

- One timeline of the whole library, newest first, grouped by capture date.
- Zoom between **year**, **month** and **week** with Ctrl + scroll wheel, a
  pinch, or the − / + control. Click a period heading to zoom into it.
- A date scrubber on the right edge jumps straight to any month.
- Full-screen viewer with keyboard and swipe navigation. It shows which folder
  each photo comes from.
- Light and dark theme. English and Dutch interface.

**Photos and video**

- JPEG, PNG, WebP, GIF, and **HEIC/HEIF** from iPhones.
- Video (`.mov`, `.mp4`, `.m4v`, `.webm`) appears in the timeline with a poster
  frame and its length. Clips play as-is, with seeking. Nothing is transcoded.
- Capture time comes from EXIF, then from the file's creation time, then from
  its modification time. WhatsApp-style file names date photos that have no
  EXIF.
- Duplicates are detected by content, including copies whose location data was
  stripped.

**Organising**

- Favorites and albums. Each person has their own.
- Select many photos at once to favorite them or add them to an album.
- Admins can correct a photo's date (written into the file itself) and delete
  photos. Deleted photos go to a trash and can be restored for 60 days.

**Sources and uploads**

- Add photos from folders on the server or from a **WebDAV** share (Nextcloud,
  ownCloud, Synology, …).
- **Preview** shows what a scan would add before anything is written. You can
  exclude subfolders by pattern.
- **Scan now** shows live progress, and lists any file that could not be read
  and why.
- Anyone signed in can upload photos from the browser. Uploads resume after a
  dropped connection.
- An **Android sync app** uploads new photos from the phone's camera roll. It
  is built but not yet tested on a real phone.

**Running it**

- One shared library for the household, with admins and readers.
- One configuration file, `memries.yaml`.
- SQLite by default, PostgreSQL optional.
- Sign-in is handled by a forward-auth proxy such as
  [tinyauth](https://tinyauth.app), or switched off on a trusted network.

## Installation

There are three ways to run Memries:

| You want to… | Use |
| --- | --- |
| Run it for real on a Debian box (Pi, mini PC, server) | [The Debian package](#on-a-debian-box) |
| Run it on your own Mac or Windows PC | [The desktop archive](#on-macos-or-windows) |
| Try it on your laptop | [Docker Compose](#try-it-with-docker-compose) |

### On a Debian box

**[INSTALL.md](INSTALL.md) is the full step-by-step guide.** It covers
Memries, tinyauth for sign-in, and nginx in front of both.

In short: download the package from the
[releases page](https://github.com/neeohw/memries/releases) and install it.
It needs Debian 13 (trixie). Take `arm64` for a Pi and other aarch64 boards,
`amd64` for a PC. You can also [build it yourself](DEVELOPER.md#building-for-release).

```bash
sudo apt install ./memries_*_arm64.deb
```

The package does the following:

- Installs the server as the `memries` systemd service on `127.0.0.1:5987`.
- Installs the web interface in `/usr/share/memries/www`.
- Installs `/etc/memries/config.yaml`. Your edits there survive upgrades.
- Generates the secret key.
- Pulls in libvips (for HEIC) and ffmpeg (for video).

A web server must sit in front of Memries. Example configurations for nginx
(own port, or under `/memries/` on an existing site) and Apache are in
`/usr/share/memries/`, and [INSTALL.md](INSTALL.md) explains how to set them up.

Removing the package leaves your photos alone. `apt purge` also deletes the
catalog and the thumbnails, which a new scan rebuilds.

### On macOS or Windows

Download the archive from the
[releases page](https://github.com/neeohw/memries/releases), unpack it and
follow the `README.txt` inside:

- **macOS** (Apple silicon, macOS 15 or newer): `memries_<version>_macos_arm64.tar.gz`
- **Windows** (64-bit): `memries_<version>_windows_amd64.zip`

A start script runs Memries on **http://localhost:5988**, for that computer
only and without sign-in. Both need [Caddy](https://caddyserver.com) and
ffmpeg, and macOS also needs libvips from Homebrew. The builds are not signed,
so the system warns the first time.

### Try it with Docker Compose

You need Docker with Compose v2, and `openssl`.

```bash
git clone https://github.com/neeohw/memries.git && cd memries

cp memries.example.yaml memries.yaml
chmod 600 memries.yaml
openssl rand -base64 32        # paste into server.session_key in memries.yaml

mkdir -p data/photos data/db data/cache   # create these yourself, before the first start
# copy some photos into data/photos/

docker compose build
docker compose up -d
```

Open **http://localhost**, click the gear icon, open **Folders**, add
`/data/photos`, and press **Scan now**.

The example configuration has **no authentication**: anyone who can reach
port 80 is an admin. That is fine on your own laptop. On a shared network,
switch to a sign-in proxy (see below) or publish Caddy on `127.0.0.1:80` only.

### Sign-in

Memries has no passwords of its own. `auth.mode` in `memries.yaml` is
required:

- **`none`**: no authentication. Everyone is the same admin. Use it only on a
  trusted machine or network. The server prints a warning on every start.
- **`proxy`**: a forward-auth proxy (tinyauth, Authelia, …) signs people in and
  passes their email in a header. [docs/tinyauth.md](docs/tinyauth.md) has the
  setup for nginx, Caddy and Traefik, plus three `curl` checks that confirm it
  is safe.

### Android sync app

Build the app with `make build-apk` (needs Docker; add `KEYSTORE=dir` to sign
it). Install the APK from `dist/apk/` on the phone and sign in with the same
address you use in the browser. New camera-roll photos and videos upload in the
background. Files that are already in the library are skipped.

## Configuration

Everything is in one file. On a Debian install that is
`/etc/memries/config.yaml`; with Compose it is `memries.yaml`. There are no
environment variables. A misspelled key stops the server instead of being
silently ignored.

| Setting | What it does |
|---|---|
| `server.addr` | Listen address. Default `:8080`. |
| `server.public_url` | The address browsers use, e.g. `http://photos.home.lan`. A wrong value shows as a blank page. |
| `server.session_key` | 32 random bytes, base64. Encrypts stored WebDAV passwords. If you change it, you have to re-enter them. |
| `database.driver` / `.dsn` | `sqlite` (a file path) or `postgres` (a URL). |
| `library.roots` | The folders an admin may add photos from. |
| `library.cache` | Where thumbnails go. Put it on your biggest disk. |
| `admins.emails` | Who may manage folders, change dates and delete. Everyone else can browse, favorite, make albums and upload. |
| `auth.mode` | `none` or `proxy`. Required. |
| `auth.default_email` | Who everyone is with `mode: none`. Default `memries@localhost`. |
| `auth.trusted_proxy_ips` | Which addresses may assert an identity (IPs or CIDRs). |
| `auth.logout_url` | Your proxy's sign-out address, linked from the Account page. |

The file contains a secret, so keep it readable by its owner only. The server
warns if it is not.

If `library.cache` is left out, they go to `$CACHE_DIRECTORY`, then `$XDG_CACHE_HOME/memries`, then
`~/.cache/memries`. To move them, stop the server, move the directory, update
the setting, and start it again. A rescan also regenerates them.

### Folders

Admins manage folders under the gear icon → **Folders**:

| Kind | Example | Notes |
|---|---|---|
| On this server | `/data/photos/family` | Must be inside one of `library.roots`. For NFS, mount the share on the host and add it as a server folder. |
| WebDAV | `https://cloud.example.com/remote.php/dav/files/me/Photos` | The connection is checked before the folder is saved. |

Scans only run when an admin presses **Scan now**. Unchanged files are skipped,
so rescans are quick, even over the network. If a folder is unreachable, the
scan reports an error and keeps that folder's photos.

To accept uploads, flag one server folder with **accept uploads**. Uploaded
files are stored there under `upload/YYYY/MM/DD/`.

## Troubleshooting

| You see | Cause and fix |
|---|---|
| `no configuration file at /etc/memries/config.yaml` | With Compose, copy `memries.example.yaml` to `memries.yaml`. |
| `missing required setting(s): ...` | The file is incomplete. The message lists every missing setting. |
| `field librarry not found in type config.Config` | A misspelled key. |
| `auth.mode is not set` | Choose `none` or `proxy`. |
| `sealer secret required` | `server.session_key` is empty. Generate one with `openssl rand -base64 32`. |
| `running with no authentication` warning | `auth.mode: none` is doing what it says. `loopback_only=false` in that line means anyone who can reach the server is an admin. |
| `listening beyond loopback with no trusted_proxy_ips set` | Bind to `127.0.0.1`, or list the proxy's address in `auth.trusted_proxy_ips`. |
| `identity headers from an untrusted peer` | Something other than your proxy tried to claim an identity. Check who can reach the server. |
| "Memries does not know who you are" | The proxy is not passing the `Remote-Email` header, or something between the proxy and Memries strips it. |
| Empty library | No folders yet. Add one under the gear icon → **Folders**, then press **Scan now**. |
| Videos missing, `video will be skipped` at startup | Install ffmpeg (`apt install ffmpeg`). |
| A video shows "can't play" | Your browser cannot decode the codec (often HEVC). Use the download link, or open it in Safari or a recent Chromium on hardware that decodes HEVC. |
| `unknown flag --build` | Older Compose. Run `docker compose build && docker compose up -d`. |

## More

- [INSTALL.md](INSTALL.md): full install on Debian with tinyauth and nginx
- [docs/tinyauth.md](docs/tinyauth.md): forward-auth setup and safety checks
- [DEVELOPER.md](DEVELOPER.md): building, testing and how the code is laid out
- [docs/adr/](docs/adr/): the design decisions behind Memries

## License

[MIT](LICENSE)
