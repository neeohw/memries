import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import {
  archiveCommand,
  dllClosure,
  importedDlls,
  licenseDir,
  main,
  parseArgs,
  targetFor,
} from './build-desktop.mjs';

const repoRoot = join(import.meta.dirname, '..', '..', '..');
const desktop = join(repoRoot, 'packaging', 'desktop');
const read = (name) => readFileSync(join(desktop, name), 'utf8');

test('parseArgs reads its flags and rejects the rest', () => {
  assert.deepEqual(parseArgs([]), { out: 'dist/desktop', version: '0.1.0', help: false });
  assert.deepEqual(parseArgs(['--out', 'x', '--version', '1.2.3']), {
    out: 'x',
    version: '1.2.3',
    help: false,
  });
  assert.throws(() => parseArgs(['--version', 'v1']), /must start with a digit/);
  assert.throws(() => parseArgs(['--out']), /missing value/);
  assert.throws(() => parseArgs(['--nope']), /unknown argument/);
});

test('targetFor names each archive and refuses what cannot be built', () => {
  assert.equal(targetFor('darwin', 'arm64').name, 'macos_arm64');
  assert.equal(targetFor('win32', 'x64').name, 'windows_amd64');
  assert.throws(() => targetFor('win32', 'arm64'), /no desktop package/);
  assert.throws(() => targetFor('linux', 'x64'), /use build-deb/);
});

test('every packaged file exists', () => {
  for (const t of [targetFor('darwin', 'arm64'), targetFor('win32', 'x64')]) {
    for (const name of [...t.files, t.readme, 'memries.example.yaml', 'Caddyfile']) {
      assert.ok(existsSync(join(desktop, name)), `missing ${name}`);
    }
  }
});

test('importedDlls reads objdump output', () => {
  const out = 'The Import Tables\n\tDLL Name: libvips-42.dll\n\tvma: x\n\tDLL Name: KERNEL32.dll\n';
  assert.deepEqual(importedDlls(out), ['libvips-42.dll', 'KERNEL32.dll']);
});

// Windows compares names without case, and DLLs import each other in circles.
test('dllClosure follows imports, skips system DLLs and survives a cycle', () => {
  const imports = {
    'app.exe': ['A.dll', 'KERNEL32.dll'],
    '/b/a.dll': ['b.dll'],
    '/b/b.dll': ['a.dll'],
  };
  const available = new Map([
    ['a.dll', '/b/a.dll'],
    ['b.dll', '/b/b.dll'],
    ['unused.dll', '/b/unused.dll'],
  ]);
  assert.deepEqual(
    dllClosure(['app.exe'], (p) => imports[p], available),
    ['/b/a.dll', '/b/b.dll'],
  );
});

test('licenseDir drops the package prefix', () => {
  assert.equal(licenseDir('mingw-w64-ucrt-x86_64-libheif'), 'libheif');
});

test('a zip is written by System32 tar, not the one on PATH', () => {
  const zip = archiveCommand({ ext: 'zip', file: 'f.zip', folder: 'f', systemRoot: 'W' });
  assert.match(zip.cmd, /^W.System32.tar\.exe$/);
  assert.equal(archiveCommand({ ext: 'tar.gz', file: 'f', folder: 'f' }).cmd, 'tar');
});

// The server, the proxy and the address a reader is told must name the same
// ports, or the package starts and shows a blank page.
test('config, Caddyfile and scripts agree', () => {
  const config = read('memries.example.yaml');
  const caddy = read('Caddyfile');
  const api = config.match(/addr: "([^"]+)"/)[1];
  const url = config.match(/public_url: (\S+)/)[1];
  assert.ok(caddy.includes(`reverse_proxy ${api}`));
  assert.ok(caddy.includes(url));
  for (const name of ['start.sh', 'start.ps1', 'README-macos.txt', 'README-windows.txt']) {
    assert.ok(read(name).includes(url), `${name} names ${url}`);
  }
});

test('both start scripts fill in both placeholders', () => {
  const marks = read('memries.example.yaml').match(/"replace-with-[^"]+"/g);
  assert.equal(marks.length, 2);
  for (const mark of marks) {
    for (const name of ['start.sh', 'start.ps1']) {
      assert.ok(read(name).includes(mark.slice(1, -1)), `${name} fills ${mark}`);
    }
  }
});

// No sign-in ships here, so nothing may listen beyond this computer.
test('the package listens on loopback only', () => {
  assert.match(read('memries.example.yaml'), /addr: "127\.0\.0\.1:/);
  assert.match(read('Caddyfile'), /bind 127\.0\.0\.1$/m);
});

test('start.ps1 is ASCII', () => {
  assert.match(read('start.ps1'), /^[\x00-\x7f]*$/); // eslint-disable-line no-control-regex
});

test('main refuses without a built interface', async () => {
  const errors = [];
  const status = await main([], {
    cwd: join(repoRoot, 'no-such-checkout'),
    platform: 'darwin',
    arch: 'arm64',
    error: (m) => errors.push(m),
    spawn: () => assert.fail('nothing should run'),
  });
  assert.equal(status, 1);
  assert.match(errors.join('\n'), /@memries\/frontend build/);
});
