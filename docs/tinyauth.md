# Putting tinyauth in front of Memries

Memries authenticates nobody. A forward-auth proxy does, and Memries reads who
it says is asking from a request header ([ADR 0032](adr/0032-identity-from-a-forward-auth-proxy.md)).
This is the proxy half of that arrangement.

**The one thing that matters:** a header is an identity only because nothing but
the proxy can set one. If Memries is reachable without going through the proxy,
anyone who can reach it can send `Remote-Email: you@example.com` and be you —
including an admin. Everything below is in service of that sentence.

If you do not want a proxy at all, `auth.mode: none` runs Memries with no
authentication: every request is one configured person and that person is an
admin. That is a fine way to run a single-user box nothing else can reach, and
the rest of this file does not apply to it — skip to
[memries.example.yaml](../memries.example.yaml), which documents it.

## What Memries needs

```yaml
auth:
  mode: proxy
  trusted_proxy_ips:
    - 127.0.0.1
  # logout_url: https://auth.example.com/api/logout
admins:
  emails:
    - you@example.com
```

`auth.mode` has no default and the server refuses to start without it. The
header names default to tinyauth's — `Remote-Email`, `Remote-User`,
`Remote-Name` — and `auth.header_*` overrides them if your proxy differs.

`admins.emails` is matched against the email the proxy asserts, so write the
addresses as the proxy knows them.

## Keeping Memries unreachable except through the proxy

Pick whichever fits the install. In order of how hard they are to get wrong:

1. **Bind to loopback.** The Debian package already does: the systemd unit
   serves on `127.0.0.1` and the web server in front proxies to it
   ([ADR 0030](adr/0030-debian-package.md)). Nothing off-box can reach it, so
   the header can only have come from the proxy. This is the arrangement to
   prefer.
2. **A private container network.** Memries on a network the proxy shares and
   nothing else does, with no published port. Set `trusted_proxy_ips` to that
   network's CIDR.
3. **A firewall.** If Memries must listen on a real address, allow the proxy's
   address and nothing else, and set `trusted_proxy_ips` to match.

Memries warns on every start-up when it is listening beyond loopback with no
`trusted_proxy_ips` set. It cannot tell a container network from a LAN from
the inside, so that warning is the most it can do.

## Strip the headers on the way in

Whatever else you do, the proxy must **remove** the identity headers from the
incoming request before it adds its own. Otherwise a browser can send
`Remote-Email` itself and the proxy will pass it straight through.

Every snippet below does this. It is the single most common way a forward-auth
setup is wrong.

## nginx

tinyauth over `auth_request`. The two `proxy_set_header … ""` lines are the
strip.

```nginx
server {
    listen 443 ssl;
    server_name photos.example.com;

    # tinyauth itself, for the login page and the logout endpoint.
    location /api/auth/ {
        proxy_pass http://127.0.0.1:3000;
        proxy_set_header Host $host;
    }

    location = /internal/auth {
        internal;
        proxy_pass http://127.0.0.1:3000/api/auth/nginx;
        proxy_pass_request_body off;
        proxy_set_header Content-Length "";
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host $http_host;
        proxy_set_header X-Forwarded-Uri $request_uri;
    }

    location / {
        auth_request /internal/auth;

        # What tinyauth answered, kept for the headers below.
        auth_request_set $auth_email $upstream_http_remote_email;
        auth_request_set $auth_user  $upstream_http_remote_user;
        auth_request_set $auth_name  $upstream_http_remote_name;

        # Send an unauthenticated visitor to tinyauth, and bring them back.
        error_page 401 = @signin;

        # Strip whatever the client sent, then assert what tinyauth said.
        # The empty values are the strip; they must come first.
        proxy_set_header Remote-Email "";
        proxy_set_header Remote-User "";
        proxy_set_header Remote-Name "";
        proxy_set_header Remote-Email $auth_email;
        proxy_set_header Remote-User  $auth_user;
        proxy_set_header Remote-Name  $auth_name;

        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_pass http://127.0.0.1:8080;
    }

    location @signin {
        return 302 https://photos.example.com/api/auth/login?redirect_uri=$scheme://$http_host$request_uri;
    }
}
```

Memries serves its own API under `/api`, and tinyauth's endpoints above are
also under `/api/auth/`. The `location /api/auth/` block is matched as a prefix
before the `location /` catch-all, so it wins — but if you mount Memries on a
subpath, keep the two apart deliberately rather than by luck.

## Caddy

```caddyfile
photos.example.com {
    # tinyauth's own pages.
    handle /api/auth/* {
        reverse_proxy 127.0.0.1:3000
    }

    handle {
        forward_auth 127.0.0.1:3000 {
            uri /api/auth/caddy
            copy_headers Remote-Email Remote-User Remote-Name
        }
        # copy_headers replaces these from the auth response, so a header the
        # client sent does not survive. Deleting them first makes that explicit
        # rather than depending on it.
        request_header -Remote-Email
        request_header -Remote-User
        request_header -Remote-Name
        reverse_proxy 127.0.0.1:8080
    }
}
```

## Traefik

```yaml
http:
  middlewares:
    tinyauth:
      forwardAuth:
        address: http://tinyauth:3000/api/auth/traefik
        authResponseHeaders:
          - Remote-Email
          - Remote-User
          - Remote-Name
    strip-identity:
      headers:
        customRequestHeaders:
          Remote-Email: ""
          Remote-User: ""
          Remote-Name: ""

  routers:
    memries:
      rule: Host(`photos.example.com`)
      middlewares:
        - strip-identity   # before tinyauth, so the client's headers go first
        - tinyauth
      service: memries
```

The middleware order is the whole point: `strip-identity` has to run before
`tinyauth`, or the client's header is what reaches Memries.

## Checking it

With the stack up, from a machine that is **not** the proxy:

```sh
# Through the proxy, signed out: tinyauth's login, not your photos.
curl -sS -o /dev/null -w '%{http_code} %{redirect_url}\n' https://photos.example.com/api/me

# Pretending to be someone, through the proxy. Must not be 200.
curl -sS -o /dev/null -w '%{http_code}\n' \
  -H 'Remote-Email: you@example.com' https://photos.example.com/api/me

# Straight at Memries, bypassing the proxy. Must not connect at all.
curl -sS -m 3 -o /dev/null -w '%{http_code}\n' \
  -H 'Remote-Email: you@example.com' http://the-box:8080/api/me
```

The second returning `200` means the proxy is not stripping the header. The
third connecting at all means Memries is reachable without the proxy. Either
one is the whole security model gone, and neither shows up in normal use.
