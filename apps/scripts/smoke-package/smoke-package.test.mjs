import assert from 'node:assert/strict';
import { test } from 'node:test';
import { configFile, finished, isJpeg, parseArgs } from './smoke-package.mjs';

test('parseArgs requires a server', () => {
  assert.equal(parseArgs(['--server', 'x']).server, 'x');
  assert.throws(() => parseArgs([]), /--server is required/);
  assert.throws(() => parseArgs(['--nope']), /unknown argument/);
});

test('configFile quotes paths, so a backslash survives YAML', () => {
  const text = configFile({ port: 1234, dir: 'C:\\tmp' });
  assert.ok(text.includes('addr: "127.0.0.1:1234"'));
  assert.ok(text.includes('C:\\\\tmp'));
});

test('finished waits, accepts a full scan and throws on anything less', () => {
  assert.equal(finished({ status: 'not_started' }, 2), false);
  assert.equal(finished({ status: 'running' }, 2), false);
  assert.equal(finished({ status: 'complete', indexed: 2 }, 2), true);
  assert.throws(() => finished({ status: 'complete', indexed: 1 }, 2), /indexed 1 of 2/);
  assert.throws(() => finished({ status: 'complete_with_errors', indexed: 1 }, 2), /ended as/);
  assert.throws(() => finished({ status: 'failed' }, 2), /ended as failed/);
});

test('isJpeg reads the magic bytes', () => {
  assert.ok(isJpeg(Uint8Array.of(0xff, 0xd8, 0xff, 0xe0)));
  assert.ok(!isJpeg(new TextEncoder().encode('<html>')));
});
