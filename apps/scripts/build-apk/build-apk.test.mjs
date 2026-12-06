import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildArgs, checkKeystore, main, parseArgs } from './build-apk.mjs';

test('parseArgs defaults to dist/apk and no key', () => {
  assert.deepEqual(parseArgs([]), { out: 'dist/apk', keystore: null, help: false });
});

test('parseArgs reads every flag and rejects the rest', () => {
  assert.deepEqual(parseArgs(['--out', 'x', '--keystore', '/k']), {
    out: 'x',
    keystore: '/k',
    help: false,
  });
  assert.throws(() => parseArgs(['--nope']), /unknown argument/);
  assert.throws(() => parseArgs(['--keystore']), /missing value/);
});

test('buildArgs passes the key as its own context, never in the repository', () => {
  const base = {
    dockerfile: '/r/docker/Dockerfile.apk',
    context: '/r/apps/android',
    outDir: '/r/dist/apk',
  };
  const unsigned = buildArgs({ ...base, keystore: null });
  assert.ok(!unsigned.includes('--build-context'));
  assert.deepEqual(unsigned.slice(-5), [
    '--target',
    'export',
    '--output',
    'type=local,dest=/r/dist/apk',
    '/r/apps/android',
  ]);
  assert.ok(unsigned.includes('linux/amd64'));

  const signed = buildArgs({ ...base, keystore: '/home/me/keys' });
  assert.equal(signed[signed.indexOf('--build-context') + 1], 'signing=/home/me/keys');
});

test('checkKeystore refuses a folder inside the repository', () => {
  assert.throws(() => checkKeystore('/r/keys', '/r', () => true), /outside the repository/);
  assert.throws(() => checkKeystore('/r', '/r', () => true), /outside the repository/);
  assert.throws(() => checkKeystore('/k', '/r', () => false), /no keystore.properties/);
  assert.equal(
    checkKeystore('/rk', '/r', () => true),
    undefined,
  );
});

test('main builds in docker and says when the APK is unsigned', async () => {
  const calls = [];
  const logs = [];
  const code = await main([], {
    cwd: '/r',
    mkdir: async () => {},
    spawn: (cmd, args) => {
      calls.push([cmd, args]);
      return { status: 0 };
    },
    log: (m) => logs.push(m),
    error: () => {},
  });
  assert.equal(code, 0);
  assert.equal(calls[0][0], 'docker');
  assert.ok(logs.some((l) => /Unsigned/.test(l)));
});

test('main fails before docker on a bad keystore', async () => {
  let spawned = false;
  const code = await main(['--keystore', '/r/inside'], {
    cwd: '/r',
    mkdir: async () => {},
    spawn: () => {
      spawned = true;
      return { status: 0 };
    },
    log: () => {},
    error: () => {},
  });
  assert.equal(code, 1);
  assert.equal(spawned, false);
});
