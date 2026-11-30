import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join, posix } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, it } from 'node:test';

// This suite is what the mismatch broke, so the guard lives beside it.
//
// The server spawns the indexer as a child and finds it by resolving
// index.IndexerBinary beside its own executable rather than through PATH
// (ADR 0004). Nothing in Go can see a Dockerfile, so an image that installs
// the indexer under another name builds, starts, serves the library, and
// fails every scan — which the suite reports as 70 scenarios failing on an
// empty timeline. Cheaper to assert the two agree.
const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');

function read(...parts) {
  return readFileSync(join(repoRoot, ...parts), 'utf8');
}

/** The name the Go code looks for beside the server. */
function indexerBinary() {
  const source = read('apps', 'backend', 'internal', 'index', 'exec.go');
  const match = source.match(/const IndexerBinary = "([^"]+)"/);
  assert.ok(match, 'IndexerBinary is not declared in internal/index/exec.go');
  return match[1];
}

/** Where the backend image puts each binary, keyed by install directory. */
function installed(dockerfile) {
  return dockerfile
    .split('\n')
    .map((line) => line.match(/^COPY --from=builder \S+ (\S+)$/))
    .filter((m) => m !== null)
    .map((m) => m[1]);
}

// reuseExistingServer lets Playwright skip the webServer command when the
// origin already answers, which skips the build with it. Running `up`
// ourselves first means Compose decides whether a rebuild is needed instead
// of an HTTP probe deciding for it.
describe('the suite', () => {
  it('brings the stack up before Playwright can reuse a stale one', () => {
    const scripts = JSON.parse(read('apps', 'e2e', 'package.json')).scripts;
    for (const name of ['test', 'test:headed']) {
      assert.match(
        scripts[name],
        /^node scripts\/stack\.mjs up &&/,
        `${name} must build the stack before running Playwright`,
      );
    }
  });
});

describe('the backend image', () => {
  const dockerfile = read('Dockerfile.backend');

  it('installs the indexer under the name the server looks for', () => {
    const paths = installed(dockerfile);
    const names = paths.map((p) => posix.basename(p));
    assert.ok(
      names.includes(indexerBinary()),
      `Dockerfile.backend installs ${names.join(', ')}; the server spawns ${indexerBinary()}`,
    );
  });

  it('puts it in the same directory as the server, which is where it looks', () => {
    const dirs = new Set(installed(dockerfile).map((p) => posix.dirname(p)));
    assert.equal(dirs.size, 1, `binaries are split across ${[...dirs].join(', ')}`);
  });

  it('starts the binary it installed', () => {
    const entry = dockerfile.match(/^ENTRYPOINT \["([^"]+)"\]/m);
    assert.ok(entry, 'Dockerfile.backend declares no ENTRYPOINT');
    const names = installed(dockerfile).map((p) => posix.basename(p));
    assert.ok(names.includes(entry[1]), `ENTRYPOINT is ${entry[1]}, which is not installed`);
  });
});
