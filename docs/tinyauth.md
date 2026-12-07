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

## tinyauth needs a name of its own

tinyauth sets its session cookie on the **parent** of its own address: from
`auth.home.lan` it signs you in for everything under `home.lan`. So it lives on
a host name of its own, beside Memries rather than under a path of it, and both
names share that parent. It refuses an IP address as its URL, and a two-label
parent such as `home.lan` is the shortest that browsers accept a cookie for.

A local username that is already an email address is the email tinyauth
asserts; a plain name becomes `name@<parent domain>`. `admins.emails` must name
whichever of the two it is. tinyauth's logout is a `POST`, which a link cannot
make, so leave `auth.logout_url` unset with it.

## nginx

[INSTALL.md](../INSTALL.md) has the complete site: tinyauth on
`auth.home.lan`, Memries on `photos.home.lan` with `auth_request` to
tinyauth's `/api/auth/nginx`. The parts that carry the security model:

```nginx
auth_request /tinyauth;
auth_request_set $tinyauth_location $upstream_http_x_tinyauth_location;
auth_request_set $tinyauth_email    $upstream_http_remote_email;
error_page 401 403 =302 $tinyauth_location;

location = /tinyauth {
    internal;
    auth_request off;
    proxy_pass http://127.0.0.1:3000/api/auth/nginx;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
    # tinyauth v5 reads the original request from this header alone.
    proxy_set_header X-Original-URL $scheme://$http_host$request_uri;
}

location ^~ /api/ {
    # Replaces whatever Remote-Email the client sent. This line is the strip.
    proxy_set_header Remote-Email $tinyauth_email;
    proxy_pass http://127.0.0.1:5987;
}
```

In nginx, `proxy_set_header` with a header's name replaces the client's
header of that name, and an empty value drops it. So setting each `Remote-*`
from tinyauth's answer is the strip. Setting it twice would send it twice.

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
