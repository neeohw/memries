import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { FIXTURE_SOURCE, SOURCES_PATH, ensureSource } from './source.mjs';

const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');

/**
 * A stand-in server. Each route is a queue of replies, so a test can say what
 * the second status poll answers without running a stack.
 */
function fakeStack(routes) {
  const calls = [];
  const fetchImpl = async (url, init = {}) => {
    const path = new URL(url).pathname;
    const key = `${init.method ?? 'GET'} ${path}`;
    calls.push({ key, headers: init.headers, body: init.body });
    const queue = routes[key];
    if (!queue) throw new Error(`unexpected ${key}`);
    const reply = queue.length > 1 ? queue.shift() : queue[0];
    return {
      ok: (reply.status ?? 200) < 400,
      status: reply.status ?? 200,
      json: async () => reply.body,
      text: async () => JSON.stringify(reply.body ?? ''),
    };
  };
  return { calls, fetchImpl, keys: () => calls.map((call) => call.key) };
}

const noSleep = async () => {};
const complete = { body: { status: 'complete', indexed: 11, discovered: 11 } };

describe('ensureSource', () => {
  it('creates the fixture Folder when the catalog has none', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [], roots: ['/data/photos'] } }],
      [`POST ${SOURCES_PATH}`]: [{ status: 201, body: { id: 's1' } }],
      'POST /api/index': [{ status: 202, body: { status: 'running' } }],
      'GET /api/index/status': [complete],
    });

    const result = await ensureSource({
      origin: 'http://localhost:18080',
      fetchImpl: stack.fetchImpl,
      sleepImpl: noSleep,
    });

    assert.equal(result.created, true);
    const created = stack.calls.find((call) => call.key === `POST ${SOURCES_PATH}`);
    assert.deepEqual(JSON.parse(created.body), FIXTURE_SOURCE);
    // The location has to be the mount point the compose file binds and the
    // one entry in library.roots, or the server answers 400.
    assert.equal(FIXTURE_SOURCE.location, '/data/photos');
  });

  it('does not create a second Folder for the same location', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [
        { body: { sources: [{ id: 's1', location: '/data/photos' }], roots: [] } },
      ],
      'POST /api/index': [{ status: 202, body: { status: 'running' } }],
      'GET /api/index/status': [complete],
    });

    const result = await ensureSource({
      origin: 'http://localhost:18080',
      fetchImpl: stack.fetchImpl,
      sleepImpl: noSleep,
    });

    assert.equal(result.created, false);
    assert.ok(!stack.keys().includes(`POST ${SOURCES_PATH}`));
  });

  // The whole point of the step: a scan that has not finished is a library
  // the first scenario would find empty.
  it('waits for the run to finish before returning', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [], roots: [] } }],
      [`POST ${SOURCES_PATH}`]: [{ status: 201, body: {} }],
      'POST /api/index': [{ status: 202, body: { status: 'running' } }],
      'GET /api/index/status': [
        { body: { status: 'running', indexed: 0, discovered: 11 } },
        { body: { status: 'running', indexed: 5, discovered: 11 } },
        complete,
      ],
    });

    await ensureSource({
      origin: 'http://localhost:18080',
      fetchImpl: stack.fetchImpl,
      sleepImpl: noSleep,
    });

    const polls = stack.keys().filter((key) => key === 'GET /api/index/status');
    assert.equal(polls.length, 3);
  });

  it('accepts a run that finished with unreadable files', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [{ location: '/data/photos' }] } }],
      'POST /api/index': [{ status: 202, body: {} }],
      'GET /api/index/status': [{ body: { status: 'complete_with_errors', failed: 1 } }],
    });
    const result = await ensureSource({
      origin: 'http://localhost:18080',
      fetchImpl: stack.fetchImpl,
      sleepImpl: noSleep,
    });
    assert.equal(result.status.status, 'complete_with_errors');
  });

  // Stack up is where this belongs precisely so a broken scan is one loud
  // failure rather than seventy quiet ones about missing photo cards.
  it('fails with the run’s own reason when the scan fails', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [] } }],
      [`POST ${SOURCES_PATH}`]: [{ status: 201, body: {} }],
      'POST /api/index': [{ status: 202, body: {} }],
      'GET /api/index/status': [
        { body: { status: 'failed', error: 'memries-indexer is not beside the server' } },
      ],
    });

    await assert.rejects(
      () =>
        ensureSource({
          origin: 'http://localhost:18080',
          fetchImpl: stack.fetchImpl,
          sleepImpl: noSleep,
        }),
      /memries-indexer is not beside the server/,
    );
  });

  it('reports an HTTP refusal with the method and path that was refused', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ status: 403, body: 'forbidden' }],
    });
    await assert.rejects(
      () =>
        ensureSource({
          origin: 'http://localhost:18080',
          fetchImpl: stack.fetchImpl,
          sleepImpl: noSleep,
        }),
      /GET \/api\/admin\/sources -> 403/,
    );
  });

  // Creating a Folder is admin-only, and in this stack the suite plays the
  // proxy that says who is asking (ADR 0032).
  it('asserts an admin identity the way the proxy would', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [{ location: '/data/photos' }] } }],
      'POST /api/index': [{ status: 202, body: {} }],
      'GET /api/index/status': [complete],
    });
    await ensureSource({
      origin: 'http://localhost:18080',
      admin: 'admin@example.com',
      fetchImpl: stack.fetchImpl,
      sleepImpl: noSleep,
    });
    for (const call of stack.calls) {
      assert.equal(call.headers['Remote-Email'], 'admin@example.com');
    }
  });

  // The 404 this guards against cost a stack build: `sources.go` registers
  // `/sources` and `api.go` mounts it under `/admin`, so neither file alone
  // shows the path a client has to call.
  it('calls the path the Go routes actually add up to', async () => {
    const api = readFileSync(join(repoRoot, 'apps/backend/internal/api/api.go'), 'utf8');
    const sources = readFileSync(join(repoRoot, 'apps/backend/internal/api/sources.go'), 'utf8');
    assert.match(api, /r\.Route\("\/admin", a\.adminRoutes\)/);
    assert.match(sources, /r\.Get\("\/sources", a\.listSources\)/);
    assert.match(sources, /r\.Post\("\/sources", a\.createSource\)/);
    assert.equal(SOURCES_PATH, '/api/admin/sources');
  });

  it('gives up with the last status rather than hanging forever', async () => {
    const stack = fakeStack({
      [`GET ${SOURCES_PATH}`]: [{ body: { sources: [{ location: '/data/photos' }] } }],
      'POST /api/index': [{ status: 202, body: {} }],
      'GET /api/index/status': [{ body: { status: 'running', indexed: 2, discovered: 11 } }],
    });
    await assert.rejects(
      () =>
        ensureSource({
          origin: 'http://localhost:18080',
          fetchImpl: stack.fetchImpl,
          sleepImpl: noSleep,
          timeoutMs: 0,
        }),
      /did not finish in 0ms \(last status running, 2 indexed of 11 discovered\)/,
    );
  });
});
