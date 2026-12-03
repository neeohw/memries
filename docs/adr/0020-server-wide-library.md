# ADR 0020 — One server-wide library, admin-managed folders

- Status: accepted
- Date: 2026-11-18
- Supersedes the owner-scoped parts of [0004](0004-cursor-paginated-photos.md),
  [0013](0013-admin-managed-sources.md) and [0014](0014-pluggable-sql-store.md)

## Context

Folders were per Owner: a Source named which user's library it fed, Photos
carried an `owner_id`, the Index ran once per Owner, and dedup was scoped so
the same file in two libraries stayed two Photos.

That shape belongs to a service with tenants. This is one person's server with
a handful of accounts on it, where the folders are a property of the machine —
whoever administers the box decides what is indexed, and everyone who signs in
is looking at the same shelf of photographs.

## Decision

### The library is server-wide

`photos` has no owner. Every signed-in reader sees the same timeline, and
`/api/photos` scopes nothing. Sources lose `owner_id` and `owner_email`
entirely; they are configured under `/api/admin/*`, which already refuses
anyone outside `MEMRIES_ADMIN_EMAILS`.

Two things fall out rather than being built:

- **Dedup is a unique index on `hash` alone.** The same bytes cannot be two
  Photos, so `freeKeyFor` — which existed only to find a second key when
  another Owner held the content-hash key — is gone.
- **There is one Index run**, keyed `library`, not one per Owner. The
  Coordinator's job map, its queued/running state and its rerun flag all stay;
  only the key became a constant.

### What stays personal

Favorites and Albums. A heart is the reader's, and so is how they file things.

Favorites moved from a **column on the photo** to a `favorites(user_key,
photo_key)` **table**, because the photo is now shared and the flag is not.
Every read of a Photo therefore takes a viewer, and `favorite` is projected as
an `EXISTS` against that reader's rows. That is why `GetPhoto`, `Photos` and
`PhotosFiltered` all grew a `viewer` parameter: the favorite flag is a fact
about a reader, and the signature now says so. The indexer passes `""`, which
matches nothing and reads false, rather than needing a second query shape.

Albums keep `owner_id`. Any Photo may go into any Album — the library is
shared — but the Album itself is owned, so `AddPhotoToAlbum` checks the Album
and only that.

### SMB is gone; browsing never shipped

Network shares are mounted by whoever runs the server and added as a local
folder. That deletes the SMB backend, its credentials path, and the go-smb2
dependency. WebDAV stays: it is plain HTTP and needs no kernel mount.

A server-side folder picker and mDNS discovery were built and then removed
before release. They are recorded here only so the absence is not mistaken for
an oversight.

### Exclude patterns

A Source carries regular expressions matched against each directory's path
below its root. They belong to that Source alone: they are compiled in
`OpenStore` from `src.Excludes` and handed to **that Source's own** storage
backend as a `SkipDirFunc`, so one folder's patterns can never reach
another's tree.

An excluded tree is hidden from the whole backend, not only from `Walk`.
`Stat` and `Get` report it as absent too, and that is load-bearing rather
than tidiness: removal was supposed to cost nothing — a tree that is not
walked is absent from the scan's `seen` set, so the prune pass soft-deletes
what an earlier run indexed — but the prune first asks whether the path still
exists, and a `Stat` that read straight through the exclude answered yes.
Adding a pattern to a folder already indexed therefore took **nothing** out
of the library, which is the one thing the feature promises. Hiding the tree
from `Stat` is what makes the promise true.

Patterns are validated when the Source is saved, so a pattern that will not
compile is reported to the reader looking at the form rather than hours later
in a log.

The Source's own root is never skippable. A pattern like `.*` would otherwise
make a Source silently index nothing.

## Consequences

- Moving an existing catalog to this model meant deleting it and reindexing.
  Schema changes since are migrations ([0014](0014-pluggable-sql-store.md)).
- `MEMRIES_ADMIN_EMAILS` is now the only thing separating an administrator
  from a reader. There is no second credential and no sudo prompt.
- Anyone who can sign in can see every photo. Accounts are a door, not a
  partition.
- The Coordinator has no default `ScopeResolver` any more. One built without
  `WithScopes` reports that rather than panicking, which is how the missing
  default was found.
- `indexer` lost its `-owner` flag; there is one library to index.
- Rows written with `type: smb` are refused with a message naming the fix
  rather than reported as an unknown type.
- **The e2e suite's worker isolation is weakened.** ADR 0012 gives each
  Playwright worker its own account, which isolated photos *because* photos
  were owner-scoped. Favorites and Albums are still per-worker, but the photo
  set is now shared, and three scenarios mutate fixtures on disk. That is not
  yet resolved.
