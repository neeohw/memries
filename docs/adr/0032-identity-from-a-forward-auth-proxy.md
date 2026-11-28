# ADR 0032 — Identity comes from a forward-auth proxy

- Status: accepted
- Date: 2026-11-28
- Replaces 0016, "Local password sign-in", which is deleted: it described
  the sign-in this removes, and an ADR that no longer describes the product is
  not kept for its history
- Related: [0013](0013-admin-managed-sources.md), [0020](0020-server-wide-library.md),
  [0028](0028-yaml-configuration.md), [0030](0030-debian-package.md)

## Context

That ADR built sign-in into Memries: argon2id hashes in the `users` table, a
gorilla cookie session, a bootstrap password in the configuration file, rate
limiting per address and per login, and a sign-in screen. Its reasoning was
that a household photo manager on a 2GB board should not run an OIDC container
that would cost more memory than the application it authenticates for.

That reasoning held for the alternative it considered. It does not hold against
a forward-auth proxy, which is a few megabytes and is already in front of this
server for TLS and subpath mounting ([0030](0030-debian-package.md)). The box
runs tinyauth.

So Memries was maintaining a small identity provider — password hashing,
session cookies, throttling, a bootstrap path, a login form, and the tests for
all of it — to avoid a dependency the deployment had anyway.

## Decision

**Memries authenticates nobody.** A forward-auth proxy does, before the request
reaches this server, and passes the result in request headers. Everything that
made up local sign-in is deleted: `internal/auth/password.go`,
`ratelimit.go`, the cookie session, `Bootstrap`, `/auth/login`,
`/auth/logout`, `admins.bootstrap_password`, `LoginScreen`, `signIn`,
`signOut`.

`internal/auth` is now one middleware and two handlers: read the asserted
identity, or refuse.

### `auth.mode` is required, with no default either way

Two arrangements are supported, and the file has to name one or the server
**refuses to start**:

- **`proxy`** — a forward-auth proxy in front asserts the identity in request
  headers.
- **`none`** — nobody is authenticated. Every request is `auth.default_email`,
  and that person is an admin.

Neither can be the default. Guessing `proxy` would refuse every request on a
box that has no proxy, with nothing to say why; guessing `none` would serve a
whole photo library to anything that could reach the port. Which of those a
deployment is, is a thing only the deployment knows — so the refusal offers
both answers and points at `docs/tinyauth.md`.

`trusted_proxy: true`, the earlier spelling of `mode: proxy`, still loads.

### With no authentication, the one person there is, is an admin

`mode: none` is for a single-user box whose port nothing else can reach — a
loopback bind behind nothing, or a network you trust. There is nobody to tell
apart, so there is nobody to ask for permission either: `IsAdmin` answers true
and `admins.emails` is ignored. Otherwise the only person who could use the
thing could not add the folder their photos are in.

**Headers are not read at all in this mode.** Honouring one would let a request
choose which account owns the albums it creates, which is a distinction this
mode does not otherwise have, and would be the only way to get a second
identity into a catalog meant to hold one.

It is said at **warning** level on every start, with the listen address and
whether that address is loopback. It is what the operator asked for, and it is
also the one setting that hands a stranger the whole library and the folder
configuration with it, so it does not get to be quiet.

`auth.trusted_proxy_ips` optionally restricts which peers may assert an
identity, as IPs or CIDRs. It is a second line of defence behind "only the
proxy can reach this", and empty means any peer — which is correct when that
is already true, and is why the server warns at start-up when it is listening
beyond loopback with no list set. A warning rather than a refusal, because a
container listening on `0.0.0.0` whose only neighbour is the proxy is the
normal deployment and there is no way for the server to tell that from the
inside.

### The email is the identity

`auth.header_email` (default `Remote-Email`) carries it. It is what the catalog
keys on, what owns albums and a chosen language, and what `admins.emails` is
matched against — so it is lowercased on the way in, as those are.

A proxy with a username but no email for someone falls back to
`auth.header_user`, because a tinyauth instance configured without addresses
should be usable rather than lock its users out. The display name comes from
`auth.header_name` when there is one.

A missing header is **a misconfiguration, not an anonymous visitor**: the only
way a request arrives without one is that the proxy is not in front of this
server, or is not passing what it was asked to. That is a 401 naming the header
it expected, and the app shows "Memries does not know who you are" with a line
about where sign-in actually happens — not a form, which would be a dead end,
and not the library.

### The row is created on first sight, once

A header identity has no row until someone appears, and albums and the chosen
language need one. The middleware upserts it the first time an email is seen
and caches the result for the process. A write per request would be a write per
thumbnail.

### Authorization stays exactly one bit

Whether the asserted email is in `admins.emails`: who may manage folders,
start a scan and stop one ([0004](0004-cursor-paginated-photos.md)). That stays
in Memries rather than moving to proxy groups, because it is the only thing
Memries decides and reading it from `memries.yaml` is one line against a
header name that differs per proxy.

Everything else was already open to every signed-in reader: one shared library,
with favorites and albums per reader ([0020](0020-server-wide-library.md)).

### Signing out belongs to the proxy

There is no session here to end. `auth.logout_url` is where the Account page's
sign-out link goes, and with none configured the section is left out rather
than offering a button with nothing to do.

## Consequences

- **The deployment is now part of the security model, and the server cannot
  check it.** `mode: proxy` on a server reachable from the LAN means anyone on
  the LAN can send `Remote-Email: admin@…` and be an admin; `mode: none` on one
  means they do not even have to bother. The required setting, the start-up
  warnings and `trusted_proxy_ips` are what make either hard to do by accident;
  none of them makes it impossible.
- **`mode: none` has no "signed out" state**, so nothing in the interface can
  express one: the Account page shows no sign-out, because there is nowhere to
  go and nothing to end.
- **`password_hash` stays in the schema, unused.** The schema is edited in
  place rather than migrated while the product is pre-release
  ([0020](0020-server-wide-library.md)), so dropping the column means wiping
  the catalog — and nobody should have to reindex 11,000 photos to remove a
  column nothing reads. It goes with the next schema change that needs a wipe
  anyway.
- `server.session_key` stays, and still matters: it seals WebDAV folder
  passwords ([0013](0013-admin-managed-sources.md)). It no longer signs a
  session, so rotating it signs nobody out — it just means re-entering folder
  passwords.
- **The e2e suite plays the proxy.** It sets `Remote-Email` on the browser
  context per worker, and the stack's Caddy passes it through. That is fine for
  a throwaway stack on loopback, and the generated config says in a comment
  that it is not a pattern to copy.
- Rate limiting went with the passwords, because there is nothing left here to
  guess. Throttling sign-in attempts is now the proxy's job, and tinyauth does
  it.
- One fewer screen, one fewer table of copy, and three fewer dependencies:
  `go mod tidy` dropped `gorilla/sessions`, `gorilla/securecookie` and
  `golang.org/x/crypto` the moment the password and the cookie went, so the
  binary that ships is smaller for it.
