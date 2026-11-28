# Isolated Playwright BDD

Real-stack browser tests against a **separate** Compose project (default `memries-e2e` on `18080`). They do not share ports or volumes with `make up`. All feature files run in one Playwright process.

Locally (no `CI`) Playwright uses at most four workers. In a pipeline (`CI=true`) it is one worker with four retries. Both are headless; `pnpm test:headed` opens real windows when you want to watch a run.

## First run

1. Docker Desktop (Compose v2) running.
2. Nothing to configure. `scripts/stack.mjs` writes `.work/memries.yaml` for the stack on every `up`, with pinned throwaway credentials, because the public URL carries the port that run leased ([ADR 0028](../../docs/adr/0028-yaml-configuration.md)).
3. Chromium for Playwright, once per machine:

```bash
pnpm install
pnpm --filter @memries/e2e exec playwright install chromium
```

4. The first `docker compose` build of backend + frontend is slow (often several minutes). Playwright waits up to 3 minutes for http://localhost:18080. If that is tight on a cold machine, start the stack yourself, then re-run tests (non-CI reuses an already-listening server):

```bash
pnpm --filter @memries/e2e run stack:up
pnpm --filter @memries/e2e test
```

`make e2e` from the app root is the same as `pnpm --filter @memries/e2e test`.
`make e2e-docker` plans the suite; `make e2e-docker-force` marks it `needs-run` so `/e2e-docker --force` can refresh last-runs.
What the suite proves — and whether its last-run passed — is on the [main README](../../README.md#end-to-end-tests). `make e2e-last-runs` fails unless that last-run is green.

No account has a password. The suite plays the authenticating proxy: `signIn` sets `Remote-Email` on the browser context to its worker's owner, and the stack's Caddy passes it through ([ADR 0032](../../docs/adr/0032-identity-from-a-forward-auth-proxy.md)).

Each parallel worker signs in as its own owner, so the workers cannot see or clear each other's data ([ADR 0012](../../docs/adr/0012-e2e-one-suite-two-profiles.md)). The accounts are listed in [`scripts/owners.mjs`](scripts/owners.mjs) and bootstrapped from `admins.emails` in the generated config; worker 0 is `admin@example.com`, so a one-worker run behaves exactly as before. Fixture JPEGs live in `apps/e2e/.work/photos/<owner>/`, one folder per account, and are all regenerated before every `stack:up`. Inside a scenario use `prepare-fixtures prepare-owner`, which rebuilds only the calling worker's folder.

## Cleanup

```bash
make e2e-down
# or: pnpm --filter @memries/e2e run stack:down
```

That stops containers and keeps both the named volumes (`caddy_e2e_data`, and so on) and `.work/`. The full reset:

```bash
make e2e-wipe
# or: pnpm --filter @memries/e2e run stack:wipe
```

That removes the named volumes **and** `.work/` — the generated config, the fixture photos, the thumbnail cache and the SQLite catalog. All four are bind mounts, so `compose down -v` alone cannot see them: `-v` removes named volumes and a host path is not one.

**Run it after any change to `0001_init.sql`.** The schema is edited in place while the product is pre-release ([ADR 0020](../../docs/adr/0020-server-wide-library.md)), and migration 0001 is `CREATE TABLE IF NOT EXISTS` and already recorded in `schema_migrations`, so a column added there only ever reaches a catalog that is rebuilt. A stale catalog fails every query naming the new column, and because identity is resolved per request the suite reports that as `500 could not record who you are` and a page saying the server is unreachable — every scenario failing for what looks like a stack problem rather than a database one.

`.work/`, `.features-gen/`, and `node_modules/` are gitignored. Neither command touches `./data/photos` from the developer stack.

## Optional: one feature file

```bash
MEMRIES_E2E_FEATURE=timeline.feature pnpm --filter @memries/e2e test
```

That still uses the `memries-e2e` stack. It does not start a second Compose project.
