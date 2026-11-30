import { E2E_OWNERS } from './owners.mjs';

/**
 * The Folder the fixtures live in, as the admin API wants it.
 *
 * `/data/photos` is the container's side of the `./.work/photos` bind mount
 * and also the only entry in `library.roots`, so it is both the folder and the
 * boundary it has to sit inside. `withinRoots` counts a root as within itself,
 * which is what makes that legal.
 */
/**
 * Where the Folder routes live: `/admin`, mounted inside `/api`.
 *
 * Spelt out as a constant because getting it wrong is a 404 that says nothing
 * about which half is wrong, and because a chi `r.Route` prefix is invisible
 * from the handler file — `sources.go` registers `/sources` and the `/admin`
 * in front of it is three hundred lines away in `api.go`. source.test.mjs
 * reads both out of the Go source and checks they still add up to this.
 */
export const SOURCES_PATH = '/api/admin/sources';

export const FIXTURE_SOURCE = Object.freeze({
  name: 'Fixtures',
  type: 'local',
  location: '/data/photos',
});

/** The statuses a finished run reports; anything else is still going. */
const DONE = new Set(['complete', 'complete_with_errors']);

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * Registers the fixture Folder and waits for its first scan.
 *
 * This is the step the suite never had, and its absence was invisible for
 * months. Photos on disk are not a library: the indexer walks one prefix per
 * Source row and `Options.Prefixes` empty "walks nothing but still prunes" —
 * so with no Folder a scan starts, finds nothing, prunes nothing, and reports
 * **complete**. Every scenario then failed on a missing photo card, which
 * reads like a frontend bug and is not one.
 *
 * It used to work because the indexer walked `library.roots` directly, which
 * made the config file the Folder. ADR 0013 turned Folders into admin-managed
 * rows and left `roots` as a bound on where one may point; the one row a
 * developer had created by hand survived in the bind-mounted catalog and kept
 * the gap hidden until a wipe took it.
 *
 * Idempotent on purpose: `pnpm test` runs `stack.mjs up` against whatever is
 * already running, so this is called far more often than a Folder is created.
 *
 * @param {object} options
 * @param {string} options.origin  Where the stack answers, e.g. http://localhost:18080
 * @param {string} [options.admin] Email to assert as the forward-auth proxy would
 * @param {typeof fetch} [options.fetchImpl]
 * @param {(ms: number) => Promise<void>} [options.sleepImpl]
 * @param {number} [options.timeoutMs]
 */
export async function ensureSource({
  origin,
  admin = E2E_OWNERS[0],
  fetchImpl = fetch,
  sleepImpl = sleep,
  timeoutMs = 180_000,
} = {}) {
  // The suite plays the authenticating proxy everywhere else too (ADR 0032);
  // Caddy passes the header through to the backend.
  const headers = { 'Remote-Email': admin, 'Content-Type': 'application/json' };
  const call = async (method, path, body) => {
    const res = await fetchImpl(`${origin}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) {
      throw new Error(`${method} ${path} -> ${res.status} ${await res.text()}`);
    }
    return res.status === 204 ? null : res.json();
  };

  const listed = await call('GET', SOURCES_PATH);
  const existing = (listed?.sources ?? []).find(
    (source) => source.location === FIXTURE_SOURCE.location,
  );
  if (!existing) {
    await call('POST', SOURCES_PATH, FIXTURE_SOURCE);
  }

  // Started explicitly rather than leaning on the rescan that Create queues.
  // On the path where the Folder was already there nothing queues anything,
  // and a wiped catalog beside a surviving Folder row has to be refilled.
  await call('POST', '/api/index');

  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const status = await call('GET', '/api/index/status');
    if (status.status === 'failed') {
      throw new Error(`index run failed: ${status.error || 'no reason given'}`);
    }
    if (DONE.has(status.status)) {
      return { created: !existing, status };
    }
    if (Date.now() >= deadline) {
      throw new Error(
        `index run did not finish in ${timeoutMs}ms (last status ${status.status}, ` +
          `${status.indexed} indexed of ${status.discovered} discovered)`,
      );
    }
    await sleepImpl(500);
  }
}
