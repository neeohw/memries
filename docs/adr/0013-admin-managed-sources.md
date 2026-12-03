# ADR 0013 — Admin-managed Sources

- Status: accepted
- Date: 2026-09-22 (revised 2026-11-24)
- Amends: [0004](0004-cursor-paginated-photos.md) (which folders an Index run walks)

## Context

The library is fed by **Sources**: folders an admin adds in the Folders tab.
Originals are read in place; Thumbs are always generated into the local cache,
so a slow or read-only Source never becomes the thumbnail store. The one
exception to "read" is the local Folder flagged to receive uploads, whose
`upload/` directory the upload service writes into
([0033](0033-photo-upload.md)).

## Decision

- **Who.** Only emails in `MEMRIES_ADMIN_EMAILS` may list, add, edit, remove
  or scan Sources (`/api/admin/sources…`). Sources are server-wide and name
  nobody ([0020](0020-server-wide-library.md)).
- **Keys.** `sources.Registry` implements `storage.Storage` over every Source.
  A Photo's `storage.path` is `<source key>/<path inside the Source>` and
  `storage.backend` is `source`, so identity, prune and `/api/original` work
  on those keys unchanged.
- **What a reader is shown.** The key is for the server; a reader is shown the
  Folder's name as the admin typed it plus the path below that Folder's root,
  as one line along the bottom of the open photo, on hover. Both halves are
  read from the `sources` table when a photo is read (`db/folders.go`), never
  copied onto the row: renaming a Folder relabels every photo in it with no
  reindex. A path whose first segment is no Folder this catalog knows — a row
  from before Sources, or one whose Folder was removed — keeps its whole path
  and is shown no name, because the bare key names nothing a reader has seen.
  The Folder's `location`, the absolute path on the server, stays admin-only.
- **Backends.** `storage.OpenLocal` requires an existing directory, so an
  unmounted disk is an error rather than an empty library that prunes
  everything. `storage.WebDAV` is read-only, so a WebDAV Folder cannot receive
  uploads. Network shares are mounted on the server and added as a local path.
- **Local paths** must be absolute and inside `MEMRIES_LOCAL_ROOT` or a
  `MEMRIES_SOURCE_ROOTS` entry, checked both literally and after resolving
  symlinks — a link inside an allowed root must not point the indexer
  elsewhere.
- **The form shows the root rather than asking for it.** `GET /admin/sources`
  returns the roots beside the list, and the folder field renders one as a
  fixed prefix with only the part below it typed. The rule was previously
  discoverable only by typing a path and being refused: the hint said "inside
  an allowed folder" without naming one. An empty field means the root
  itself, which is how "add the whole folder" is said, so Connect stays
  available with nothing typed. A pasted absolute path that repeats the root
  is absorbed rather than doubled. With several roots each is a button; with
  none the field is a plain absolute path, as before. A stored path under no
  root — the roots changed after it was saved — falls back to that same plain
  field and says what is wrong, because an uneditable Source would be worse
  than an invalid one.
- **Credentials** go in the username and password fields; userinfo in the
  location is rejected. They are sealed with AES-256-GCM keyed from
  `MEMRIES_SESSION_KEY` and never returned, only `has_password`.
- **Probe before save.** Creating or editing a Source opens it and lists until
  the first file, with a 15s budget. A typo, a bad password or an unreachable
  host comes back as a 400 while the admin is still looking at the form.
- **Excludes.** A Source carries regex patterns matched against each
  directory's path below its root; a matching tree is never walked
  ([0020](0020-server-wide-library.md)).
- **Index run.** The coordinator resolves Sources into scopes and walks each.
  A Source whose walk fails counts as one failure (`complete_with_errors`) and
  **its photos are not pruned** — a sleeping NAS must not empty the library.
  The run fails only if every Source fails. Files are read once, and a file
  whose size and mtime match is skipped without reading.
- **Status probes** count media on local Sources only; remote ones rescan when
  an admin adds, edits, removes or scans them.

## Consequences

- With no Sources the reader sees "No photo folders are connected yet", and an
  admin gets an "Add a folder" shortcut.
- Rotating `MEMRIES_SESSION_KEY` means re-entering Source passwords.
- NFS and SMB are supported by mounting on the host and adding the path.
- Size + mtime skipping trusts the remote clock. Use `indexer -force` after
  restoring files with preserved mtimes but different bytes.
- One process-wide index slot; large remote Sources are walked sequentially.
- No change notifications from WebDAV; rescans are admin- or login-triggered.
