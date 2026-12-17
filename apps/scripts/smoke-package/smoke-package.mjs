#!/usr/bin/env node
import { spawn } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { setTimeout as sleep } from 'node:timers/promises';

const USAGE = `Usage: smoke-package --server PATH

Prove a packaged server works on this machine (ADR 0037): start it on a
throwaway library holding one JPEG and one HEIC, scan, and fetch both
thumbnails. That covers what a build cannot show: the shared libraries
resolve, the server finds the indexer beside it, and HEIC decodes.
`;

const DEADLINE_MS = 120_000;

/**
 * @param {string[]} argv
 */
export function parseArgs(argv) {
  const out = { server: '', help: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--help' || arg === '-h') out.help = true;
    else if (arg === '--server') {
      out.server = argv[i + 1] ?? '';
      i += 1;
    } else throw new Error(`unknown argument: ${arg}`);
  }
  if (!out.help && !out.server) throw new Error('--server is required');
  return out;
}

/** JSON strings are YAML strings, which settles Windows' backslashes. */
export function configFile({ port, dir }) {
  return [
    'server:',
    `  addr: "127.0.0.1:${port}"`,
    `  public_url: "http://127.0.0.1:${port}"`,
    `  session_key: "${Buffer.alloc(32, 7).toString('base64')}"`,
    'database:',
    '  driver: sqlite',
    `  dsn: ${JSON.stringify(join(dir, 'db', 'memries.db'))}`,
    'library:',
    '  roots:',
    `    - ${JSON.stringify(join(dir, 'photos'))}`,
    `  cache: ${JSON.stringify(join(dir, 'cache'))}`,
    'auth:',
    '  mode: none',
    '',
  ].join('\n');
}

/**
 * finished reads an index status: false while there is more to wait for, true
 * once the run is done, and a throw when it went wrong. "not_started" is not
 * done: the run that adding a folder queues may not have begun.
 */
export function finished(status, want) {
  if (['failed', 'stopped', 'complete_with_errors'].includes(status.status)) {
    throw new Error(`scan ended as ${status.status}: ${JSON.stringify(status)}`);
  }
  if (status.status !== 'complete') return false;
  if (status.indexed !== want) {
    throw new Error(`scan indexed ${status.indexed} of ${want}: ${JSON.stringify(status)}`);
  }
  return true;
}

export function isJpeg(bytes) {
  return bytes.length > 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff;
}

function freePort() {
  return new Promise((done, fail) => {
    const s = createServer();
    s.once('error', fail);
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address();
      s.close(() => done(port));
    });
  });
}

async function check({ base, photos, want, exited }) {
  const deadline = Date.now() + DEADLINE_MS;
  const until = async (what, probe) => {
    for (;;) {
      if (exited()) throw new Error(`the server exited while waiting for ${what}`);
      if (await probe()) return;
      if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
      await sleep(250);
    }
  };
  const api = async (path, init) => {
    const res = await fetch(base + path, init);
    if (!res.ok) throw new Error(`${path}: ${res.status} ${await res.text()}`);
    return res;
  };

  await until('the server to answer', () =>
    fetch(`${base}/healthz`).then(
      (r) => r.ok,
      () => false,
    ),
  );
  // Adding a Folder queues the scan.
  await api('/api/admin/sources', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: 'Smoke', type: 'local', location: photos }),
  });
  await until('the scan', async () => finished(await (await api('/api/index/status')).json(), want));

  const page = await (await api('/api/photos')).json();
  if (page.photos.length !== want) throw new Error(`${page.photos.length} photos, want ${want}`);
  for (const photo of page.photos) {
    const res = await api(`/api/thumb/${encodeURIComponent(photo._key)}?size=256`);
    if (!isJpeg(new Uint8Array(await res.arrayBuffer()))) {
      throw new Error(`thumbnail of ${photo._key} is not a JPEG`);
    }
  }
}

/**
 * @param {string[]} argv
 */
export async function main(argv) {
  let args;
  try {
    args = parseArgs(argv);
  } catch (err) {
    console.error(err instanceof Error ? err.message : String(err));
    console.error(USAGE.trim());
    return 1;
  }
  if (args.help) {
    console.log(USAGE.trim());
    return 0;
  }

  const fixtures = resolve(
    dirname(fileURLToPath(import.meta.url)),
    '../../backend/internal/exif/testdata',
  );
  const dir = mkdtempSync(join(tmpdir(), 'memries-smoke-'));
  const photos = join(dir, 'photos');
  for (const name of ['photos', 'db', 'cache']) mkdirSync(join(dir, name));
  const files = ['exif.jpg', 'exif.heic'];
  for (const name of files) copyFileSync(join(fixtures, name), join(photos, name));

  const port = await freePort();
  const config = join(dir, 'memries.yaml');
  writeFileSync(config, configFile({ port, dir }), { mode: 0o600 });

  const child = spawn(resolve(args.server), ['--config', config], { stdio: 'inherit' });
  let gone = false;
  const exit = new Promise((done) => {
    child.once('error', (err) => {
      console.error(err.message);
      gone = true;
      done();
    });
    child.once('exit', () => {
      gone = true;
      done();
    });
  });
  try {
    await check({
      base: `http://127.0.0.1:${port}`,
      photos,
      want: files.length,
      exited: () => gone,
    });
    console.log('smoke test passed: JPEG and HEIC scanned, thumbnails served');
    return 0;
  } catch (err) {
    console.error(`smoke test failed: ${err instanceof Error ? err.message : err}`);
    return 1;
  } finally {
    if (!gone) child.kill();
    await exit;
    rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  process.exit(await main(process.argv.slice(2)));
}
