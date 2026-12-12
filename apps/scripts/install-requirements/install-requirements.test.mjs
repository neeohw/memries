import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { createDeps, main } from './install-requirements.mjs';
import {
  GO_VERSION,
  NODE_VERSION,
  goSatisfies,
  goTarballUrl,
  nodeSatisfies,
  nodeTarballUrl,
  parseGoVersion,
  parseNodeMajor,
} from './versions.mjs';

describe('version helpers', () => {
  it('accepts Node 22+ and Go 1.26+', () => {
    assert.equal(parseNodeMajor('v22.23.2'), 22);
    assert.equal(nodeSatisfies('v20.18.2'), false);
    assert.equal(nodeSatisfies('v22.23.2'), true);
    assert.deepEqual(parseGoVersion('go version go1.26.11 linux/amd64'), {
      major: 1,
      minor: 26,
      patch: 11,
    });
    assert.equal(goSatisfies('go version go1.25.0 linux/amd64'), false);
    assert.equal(goSatisfies('go version go1.26.11 linux/amd64'), true);
    assert.equal(goSatisfies('go version go1.27.4 linux/amd64'), true);
  });

  it('builds official linux tarball URLs', () => {
    assert.equal(
      nodeTarballUrl('x64'),
      `https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-x64.tar.gz`,
    );
    assert.equal(goTarballUrl('arm64'), `https://go.dev/dl/go${GO_VERSION}.linux-arm64.tar.gz`);
  });

  it('builds official macOS tarball URLs', () => {
    assert.equal(
      nodeTarballUrl('arm64', 'darwin'),
      `https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-darwin-arm64.tar.gz`,
    );
    assert.equal(
      goTarballUrl('x64', 'darwin'),
      `https://go.dev/dl/go${GO_VERSION}.darwin-amd64.tar.gz`,
    );
  });
});

describe('main', () => {
  it('downloads official tarballs on Linux when tools are missing', async () => {
    const downloads = [];
    await main([], {
      platform: () => 'linux',
      arch: () => 'x64',
      nodeOk: () => false,
      goFound: () => false,
      goOk: () => false,
      prefix: () => '/tmp/tools',
      nodeDistVersion: NODE_VERSION,
      goDistVersion: GO_VERSION,
      installTarball: async (opts) => downloads.push(opts),
      enableCorepack: () => {},
      log: () => {},
    });
    assert.equal(downloads.length, 2);
    assert.equal(downloads[0].url, nodeTarballUrl('x64'));
    assert.equal(downloads[0].strip, 1);
    assert.equal(downloads[1].url, goTarballUrl('x64'));
    assert.equal(downloads[1].strip, 0);
  });

  it('skips the Go tarball when any Go is already found', async () => {
    const downloads = [];
    const logs = [];
    await main([], {
      platform: () => 'linux',
      arch: () => 'x64',
      nodeOk: () => true,
      nodeVersion: () => 'v22.23.2',
      goFound: () => true,
      goVersion: () => 'go version go1.22.5 linux/amd64',
      installTarball: async (opts) => downloads.push(opts),
      enableCorepack: () => {},
      log: (msg) => logs.push(String(msg)),
    });
    assert.deepEqual(downloads, []);
    assert.ok(logs.some((line) => /skipping install and update/i.test(line)));
  });

  it('skips corepack enable when pnpm is already found', () => {
    const spawned = [];
    const logs = [];
    const deps = createDeps({
      pnpmFound: () => true,
      pnpmVersion: () => '9.15.9',
      spawn: (cmd, args) => {
        spawned.push([cmd, ...(args || [])]);
        return { status: 0, stdout: '', stderr: '' };
      },
      log: (msg) => logs.push(String(msg)),
    });
    deps.enableCorepack();
    assert.deepEqual(spawned, []);
    assert.ok(logs.some((line) => /skipping corepack enable/i.test(line)));
  });

  it('rejects a platform it has no installer for', async () => {
    await assert.rejects(
      main([], { platform: () => 'win32', log: () => {} }),
      /Use Linux or macOS/,
    );
  });

  it('downloads official tarballs on macOS when tools are missing', async () => {
    const downloads = [];
    await main([], {
      platform: () => 'darwin',
      arch: () => 'arm64',
      nodeOk: () => false,
      goFound: () => false,
      goOk: () => false,
      prefix: () => '/tmp/tools',
      nodeDistVersion: NODE_VERSION,
      goDistVersion: GO_VERSION,
      installTarball: async (opts) => downloads.push(opts),
      enableCorepack: () => {},
      log: () => {},
    });
    assert.equal(downloads.length, 2);
    assert.equal(
      downloads[0].url,
      `https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-darwin-arm64.tar.gz`,
    );
    assert.equal(downloads[0].strip, 1);
    assert.equal(downloads[1].url, `https://go.dev/dl/go${GO_VERSION}.darwin-arm64.tar.gz`);
    assert.equal(downloads[1].strip, 0);
  });
});
