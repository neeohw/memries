# 0012. One e2e suite, two Playwright profiles

- Status: Accepted
- Date: 2026-08-28
- Source type: Internal decision (test orchestration)
- Supersedes: the per-feature stacks that preceded it, and the e2e slices in [0010](0010-memries-platform-quality-shelf.md)

## Key thesis

`/e2e-docker` plans and records **one** Playwright suite against **one** Compose stack (`memries-e2e` on 18080), one test at a time, headless, in both profiles. There are no per-feature stacks, slots, or worktrees.

## Context

ADR 0009 isolated each `.feature` file on the 19000 port band so four child agents could run in parallel. That cost Docker RAM, lease machinery, and sequential slices. The desktop can run the whole suite in one Playwright process. Pipelines need the opposite: serial, headless, retries.

## Amendment, 2026-11-19 — headless by default

The local profile ran headed so a developer could watch. A headed Chromium is
a real desktop application: the window server brings it to the front when it
launches, and Playwright cannot ask for a background window. With four workers
over a suite this size that is a window stealing focus every few seconds,
which makes the machine unusable for anything else while the suite runs.

Both profiles are now headless. `pnpm --filter @memries/e2e test:headed`
passes `--headed` for the times watching is the point.

## Amendment, 2026-11-30 — the suite registers its own Folder, and runs serially

Two things were wrong at once, and the second hid behind the first.

**The suite never created a Folder.** Fixture JPEGs on disk are not a library:
the indexer walks one storage prefix per Source row, and `Options.Prefixes`
empty "walks nothing but still prunes the Owner's Photos whose files are gone"
([apps/backend/internal/index/indexer.go](../../apps/backend/internal/index/indexer.go)).
With no Folder, a scan starts, finds nothing, and reports **complete** — so the
failure surfaced as 72 scenarios timing out on a missing photo card, which
reads like a frontend bug and is not one. The suite could do without the step
because the indexer used to walk `library.roots` directly, which made the
generated config the Folder. [0013](0013-admin-managed-sources.md) turned
Folders into admin-managed rows and left `roots` as a bound on where one may
point; a row some developer had added by hand survived in the bind-mounted
catalog and kept the gap invisible for months, until a wipe took it.
[`apps/e2e/scripts/source.mjs`](../../apps/e2e/scripts/source.mjs) now registers
`/data/photos` after the backend answers and waits for the first scan to
finish, so a broken scan is one loud failure at stack up instead of seventy
quiet ones.

**One worker, not four.** The 2026-11-18 amendment gave each worker its own
owner and its own photo folder named after the email. The accounts were right
and remain: `/api/e2e/reset` is owner-scoped, and one shared account meant one
worker's teardown dropping another's albums mid-scenario — 25 failures where
`--workers=1` reported 1. The *folders* are gone.
[0020](0020-server-wide-library.md) made the library server-wide, which ends
filesystem isolation as a strategy rather than merely complicating it: dedup is
a single `idx_photos_hash` over the whole catalog, not `(owner_id, hash)`, and
the fixtures are solid colours, so four copies of `july.jpg` are four identical
byte streams that collapse into one Photo row pointing at whichever file the
walk reached first. `remove-photo` then deleted a file the catalog was not
referring to, and the prune scenario watched nothing change. No arrangement of
directories can fix that, because the thing being shared is the hash index.

So: one fixture folder, and `workers: 1` in both profiles. The three scenarios
that mutate fixtures on disk (`set-exif`, `remove-photo`, `relocate-photo`)
each rescan the whole library afterwards, and two of those at once means one
scan reading the other's half-finished state. `prepare-fixtures` loses its
`--owner` flag and its `prepare-owner` command; `prepare` rebuilds the folder,
and bare `prepare-fixtures` also makes the cache and catalog directories, which
is stack up's business.

Parallelism is available again the day the suite gets a stack per worker, or
stops mutating shared fixtures. `MEMRIES_BOOTSTRAP_PASSWORD` being the only way
an account exists ([0032](0032-identity-from-a-forward-auth-proxy.md)) means the
emails have to be in the stack's environment before the suite starts, so asking
for more workers than there are accounts stays an error naming the fix rather
than a silent fall back to sharing.

The stack was always shared and still is: one backend process, one SQLite file
(WAL, `busy_timeout` 10s, one connection), one thumbnail cache, and an index
coordinator with a single run slot.

## Decision

1. One Compose project, `memries-e2e`, default host ports 18080–18081 / 15173 / 18529 / 15556. `make e2e` is the only suite entry. `MEMRIES_E2E_FEATURE` remains an optional filter, not an isolation path.
2. Playwright profile comes from `process.env.CI` via [`apps/e2e/scripts/e2e-profile.mjs`](../../apps/e2e/scripts/e2e-profile.mjs). Both run `workers: 1`, `fullyParallel: false`, headless; see the amendment above for why.
   - No `CI`: `retries: 0`, no trace/screenshot, reporter `list`.
   - `CI=true`: `retries: 4`, `forbidOnly`, reporter `list` + `github`, `trace: 'on-first-retry'`, `screenshot: 'only-on-failure'`.
3. Stack up registers the fixture Folder and waits for its first scan ([`apps/e2e/scripts/source.mjs`](../../apps/e2e/scripts/source.mjs)). `pnpm test` runs `stack.mjs up` itself, so the step cannot be skipped by a stack that happens to be running already.
4. `/e2e-docker` is parent-only in this checkout: `plan` (dry JSON) → optional coverage under `apps/e2e/` → `make e2e` → `record memries`. No child agents, no merge/close of feature worktrees.
5. last-runs has one id `memries`. The first `record` drops leftover per-feature keys. `lastCommit` advances only on pass. README tag is one suite line; the catalog keeps feature blurbs and marks them from that finding.
6. `/platform-quality` wave **e2e** is the same parent flow. After it, `--wave 2` (lint). No `--wave 1.2`. Lint/format/a11y still fan out (cap 4).
7. `--force` marks the suite `needs-run`. Docker Desktop must be running or the plan skips with `docker-unavailable`.

## Consequences

- Opening Memries as its own workspace is enough to plan, run, and record the suite.
- The suite is serial in both profiles, and a local run takes roughly twenty
  minutes. That is the price of a server-wide library; see the amendment above.
- A fresh catalog needs no manual setup. `make e2e-wipe` followed by `make e2e`
  rebuilds the fixtures, the Folder and the index from nothing.
- The Platform umbrella must not be edited from a Memries-only change.
