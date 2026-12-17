# Installing Memries behind tinyauth and nginx

This is the whole install on one Debian machine (the Pi, or any trixie box):
Memries from its `.deb`, [tinyauth](https://tinyauth.app) for sign-in, and
nginx in front of both. Plain HTTP on a home network; TLS is left out.

```
browser / phone ──► nginx :80 ──► photos.home.lan ──► memries   127.0.0.1:5987
                               │        (auth_request ──► tinyauth)
                               └► auth.home.lan   ──► tinyauth 127.0.0.1:3000
```

Memries authenticates nobody. tinyauth does, and nginx passes the email it
vouches for to Memries in a `Remote-Email` header
([ADR 0032](docs/adr/0032-identity-from-a-forward-auth-proxy.md)). Both
services listen on loopback only, so nginx is the only way in and the only
thing that can set that header. [docs/tinyauth.md](docs/tinyauth.md)
explains why each piece is there.

Throughout, replace:

| placeholder | meaning |
| --- | --- |
| `192.168.1.10` | the box's address on your network |
| `photos.home.lan` | the name you browse Memries on |
| `auth.home.lan` | the name tinyauth's sign-in page is on |
| `you@example.com` | your username in tinyauth, and the Memries admin |

## 1. Two names for the box

tinyauth needs a **name**, not an address: it refuses to start with an IP
address as its URL. It also signs you in once for every name under one parent
domain: with its page on `auth.home.lan`, the cookie is for `home.lan`, so
`photos.home.lan` receives it too. Use two names under the same parent, and
make the parent at least two labels: with `auth.lan`, the parent would be the
bare `lan`, and browsers refuse cookies for that.

Every device that opens Memries has to resolve both names, the phone with
the sync app included. That rules out `/etc/hosts` on a laptop. Add them where
your network answers DNS:

- **Your router**, under local DNS / DNS records / static hosts. Most
  routers can do this.
- **Pi-hole or AdGuard Home**, under Local DNS records.
- **dnsmasq on the box**, if nothing else serves DNS. Then point your
  router's DHCP DNS server at the box:

  ```bash
  sudo apt install dnsmasq
  echo 'address=/home.lan/192.168.1.10' | sudo tee /etc/dnsmasq.d/memries.conf
  sudo systemctl restart dnsmasq
  ```

Do not use `.local`: that is mDNS, and Android does not resolve names under
it.

Check from a laptop and from the phone's browser:

```bash
ping -c1 photos.home.lan
ping -c1 auth.home.lan
```

## 2. Memries

Download the package for the box from the
[releases page](https://github.com/neeohw/memries/releases): `arm64` for a Pi,
`amd64` for a PC. Or build it on your development machine (it needs Docker):

```bash
make build-deb           # -> dist/deb/memries_<version>_arm64.deb
scp dist/deb/memries_*_arm64.deb box:
```

On the box:

```bash
sudo apt install nginx ./memries_*_arm64.deb
```

That installs the API as the `memries` systemd service on `127.0.0.1:5987`,
the web interface in `/usr/share/memries/www`, and
`/etc/memries/config.yaml`. It also generates a session key and starts the
service.

Edit the configuration:

```bash
sudoedit /etc/memries/config.yaml
```

```yaml
server:
  addr: "127.0.0.1:5987"                # leave as is: loopback only
  public_url: http://photos.home.lan    # exactly what the browser uses
  session_key: "..."                    # generated on install; leave it

library:
  roots:
    - /media/sdhc/photos                # where your photos are
  cache: /media/sdhc/memries/thumbs     # thumbnails; the roomiest disk

auth:
  mode: proxy
  trusted_proxy_ips:
    - 127.0.0.1
    - ::1
  # No logout_url: tinyauth's logout is a POST, and Memries links to it.

admins:
  emails:
    - you@example.com                   # as tinyauth reports it, see step 3
```

If the photos are outside `/media`, let the service reach them, then restart
it:

```bash
sudo systemctl edit memries      # [Service]  ReadWritePaths=/srv/photos
sudo systemctl restart memries
systemctl status memries         # active (running)
```

## 3. tinyauth

tinyauth publishes a single binary. These steps use v5.2.0, the current
release; on a newer release, check its notes for renamed settings.

```bash
cd /tmp
curl -fLO https://github.com/tinyauthapp/tinyauth/releases/download/v5.2.0/tinyauth-arm64
echo '373ff8eb72e437925f9222953767612e13bb5da71173af16ab91c562cc7abd18  tinyauth-arm64' | sha256sum -c
sudo install -m 755 tinyauth-arm64 /usr/local/bin/tinyauth
```

On an amd64 box, download `tinyauth-amd64` instead; its checksum is on the
release page.

### A user

```bash
tinyauth user create --interactive
```

Give your email address as the username. tinyauth uses a username that is
already an email address as the email it asserts. A plain name like `alice`
becomes `alice@home.lan` instead, and that is the address `admins.emails`
must then name. Answer **No** to "Format the output for Docker?".

The command prints the same user three ways: as an environment variable, as a
CLI flag, and as a YAML config. Any of them would work. This guide uses
`TINYAUTH_AUTH_USERSFILE` instead, a file that tinyauth reads one
`username:hash` per line. That keeps the password hashes out of the settings
file: a new person is one more line and `sudo systemctl restart tinyauth`. Take the
`username:hash` part, everything after `--auth.users=` in the CLI flags line,
and put it in the users file:

```bash
sudo mkdir -p /etc/tinyauth
sudoedit /etc/tinyauth/users          # you@example.com:$2a$10$...
```

### Its settings

```bash
sudoedit /etc/tinyauth/tinyauth.env
```

```ini
TINYAUTH_APPURL=http://auth.home.lan
TINYAUTH_SERVER_ADDRESS=127.0.0.1
TINYAUTH_SERVER_PORT=3000
TINYAUTH_AUTH_TRUSTEDPROXIES=127.0.0.1
TINYAUTH_DATABASE_PATH=/var/lib/tinyauth/tinyauth.db
# 30 days. The default is one day, after which the sync app on the phone has
# to be signed in again.
TINYAUTH_AUTH_SESSIONEXPIRY=2592000
```

tinyauth refuses to start when a `TINYAUTH_` setting is wrong, and names the
setting it could not read.

### A service

```bash
sudoedit /etc/systemd/system/tinyauth.service
```

```ini
[Unit]
Description=tinyauth
After=network-online.target
Wants=network-online.target

[Service]
DynamicUser=yes
StateDirectory=tinyauth
EnvironmentFile=/etc/tinyauth/tinyauth.env
# The users file is root's alone; systemd hands the service a copy.
LoadCredential=users:/etc/tinyauth/users
Environment=TINYAUTH_AUTH_USERSFILE=%d/users
ExecStart=/usr/local/bin/tinyauth
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes

[Install]
WantedBy=multi-user.target
```

`DynamicUser` runs it under a throwaway account, so the two files can stay
readable by root alone: systemd reads them and passes them on.

```bash
sudo chmod 600 /etc/tinyauth/users /etc/tinyauth/tinyauth.env
sudo systemctl daemon-reload
sudo systemctl enable --now tinyauth
systemctl status tinyauth        # active (running)
curl -s http://127.0.0.1:3000/api/healthz
```

## 4. nginx

One site holds both names. tinyauth's page goes on `auth.home.lan`. On
`photos.home.lan`, every request is first checked with tinyauth
(`auth_request`), and only then served.

```bash
sudoedit /etc/nginx/sites-available/memries
```

```nginx
# tinyauth's sign-in page.
server {
    listen 80;
    listen [::]:80;
    server_name auth.home.lan;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}

# Memries, signed in through tinyauth.
server {
    listen 80;
    listen [::]:80;
    server_name photos.home.lan;

    root /usr/share/memries/www;
    index index.html;

    # Every request below asks tinyauth first: the interface as well as the
    # API, so a signed-out visitor lands on the sign-in page rather than an
    # app that cannot load anything.
    auth_request /tinyauth;
    auth_request_set $tinyauth_location $upstream_http_x_tinyauth_location;
    auth_request_set $tinyauth_email    $upstream_http_remote_email;
    auth_request_set $tinyauth_user     $upstream_http_remote_user;
    auth_request_set $tinyauth_name     $upstream_http_remote_name;

    # 401: signed out. 403: signed in but not allowed. tinyauth names the
    # page to send each to, with the way back in it.
    error_page 401 403 =302 $tinyauth_location;

    location = /tinyauth {
        internal;
        auth_request off;
        proxy_pass http://127.0.0.1:3000/api/auth/nginx;
        proxy_pass_request_body off;
        proxy_set_header Content-Length "";
        proxy_set_header X-Original-URL $scheme://$http_host$request_uri;
        proxy_set_header X-Original-Method $request_method;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }

    location /assets/ {
        expires 1y;
        add_header Cache-Control "public, immutable";
    }

    location = /index.html {
        add_header Cache-Control "no-cache";
    }

    location ^~ /api/ {
        proxy_pass http://127.0.0.1:5987;
        proxy_http_version 1.1;

        # Who is asking, as tinyauth said. Each of these replaces whatever
        # header of that name the client sent. Do not remove them: a header
        # that survived from the client would let anyone name themselves.
        proxy_set_header Remote-Email $tinyauth_email;
        proxy_set_header Remote-User  $tinyauth_user;
        proxy_set_header Remote-Name  $tinyauth_name;

        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # Originals stream with byte ranges and run to hundreds of megabytes,
        # and uploads arrive in chunks; neither should be buffered to disk.
        proxy_buffering off;
        proxy_request_buffering off;
        client_max_body_size 0;
        proxy_read_timeout 600s;
        send_timeout 600s;
    }
}
```

`proxy_read_timeout` is ten minutes because the last chunk of an upload
waits while Memries indexes the file. On a long video, that means reading it
whole and taking a poster frame.

```bash
sudo ln -s /etc/nginx/sites-available/memries /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

This replaces `/usr/share/memries/nginx.conf` (the site on port 5988 with
nothing in front). Enable this one or that one, not both.

## 5. First sign-in

Open **http://photos.home.lan**. You land on tinyauth's sign-in page at
`auth.home.lan`, sign in, and come back to Memries.

If Memries treats you as a reader rather than an admin, the gear has no
**Folders** page. Open **http://photos.home.lan/api/me** to see the email
tinyauth asserted. Put exactly that address under `admins.emails`, then run
`sudo systemctl restart memries`.

Then, as admin, open the gear → **Folders**:

1. Add a Folder under one of `library.roots` and press **Scan now**.
2. For uploads, and for the [Android sync app](docs/adr/0034-android-sync-app.md),
   flag one Folder **accepts uploads**
   ([ADR 0033](docs/adr/0033-photo-upload.md)). Uploads land there.

In the sync app, the address is `http://photos.home.lan`. **Sign in** opens
the same tinyauth page.

## 6. Check that only tinyauth lets anyone in

Run these from a laptop, **not** from the box:

```bash
# Signed out: a redirect to auth.home.lan, not your photos.
curl -sS -o /dev/null -w '%{http_code} %{redirect_url}\n' http://photos.home.lan/api/me

# Naming yourself: still the redirect, never 200.
curl -sS -o /dev/null -w '%{http_code}\n' \
  -H 'Remote-Email: you@example.com' http://photos.home.lan/api/me

# Memries and tinyauth directly: neither may connect.
curl -sS -m 3 http://192.168.1.10:5987/api/me
curl -sS -m 3 http://192.168.1.10:3000/
```

A `200` from the second command means anyone can sign in as you. A connection
from either of the last two means nginx can be bypassed. If you see either
one, stop and fix it before you use the box.

## Updating

```bash
sudo apt install ./memries_<new version>_arm64.deb   # keeps config.yaml
```

For tinyauth, install the new binary over `/usr/local/bin/tinyauth`, then
`sudo systemctl restart tinyauth`.

## When it does not work

| symptom | look at |
| --- | --- |
| tinyauth does not start | `journalctl -u tinyauth`: it names the setting it could not read; an IP address in `TINYAUTH_APPURL` is refused |
| sign-in loops back to the sign-in page | both names under one parent of at least two labels (step 1); the phone and the laptop resolve both |
| "Memries does not know who you are" | the `Remote-*` lines in the `/api/` block; `journalctl -u memries` |
| blank page, CORS errors in the console | `public_url` is not exactly `http://photos.home.lan` |
| `502 Bad Gateway` | `systemctl status memries tinyauth` |
| large uploads fail | `client_max_body_size 0` and the timeouts in the `/api/` block |
