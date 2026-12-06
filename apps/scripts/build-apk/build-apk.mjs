#!/usr/bin/env node
import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdir } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const DEFAULT_OUT = 'dist/apk';
// Google ships the Android build tools for x86_64 Linux only.
const PLATFORM = 'linux/amd64';

const USAGE = `Usage: build-apk [--out DIR] [--keystore DIR]

Build the Android sync app (ADR 0034) in a container: unit tests, then the
release APK, into ${DEFAULT_OUT}/ by default. The host needs Docker and
nothing else.

--keystore DIR is a folder outside the repository holding keystore.properties
(storeFile, storePassword, keyAlias, keyPassword; storeFile relative to the
folder) and the key it names. Without it the APK is unsigned and Android will
not install it.
`;

/**
 * @param {string[]} argv
 * @returns {{ out: string, keystore: string | null, help: boolean }}
 */
export function parseArgs(argv) {
  const out = { out: DEFAULT_OUT, keystore: null, help: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--help' || arg === '-h') {
      out.help = true;
      continue;
    }
    const take = () => {
      const value = argv[i + 1];
      if (!value || value.startsWith('-')) {
        throw new Error(`missing value for ${arg}`);
      }
      i += 1;
      return value;
    };
    if (arg === '--out') out.out = take();
    else if (arg === '--keystore') out.keystore = take();
    else throw new Error(`unknown argument: ${arg}`);
  }
  return out;
}

/**
 * The key must not end up in the repository's build context, so it travels
 * as a named context of its own, bound read-only for the one Gradle step.
 * @param {{ dockerfile: string, context: string, outDir: string, keystore: string | null }} opts
 * @returns {string[]}
 */
export function buildArgs({ dockerfile, context, outDir, keystore }) {
  return [
    'buildx',
    'build',
    '--platform',
    PLATFORM,
    ...(keystore ? ['--build-context', `signing=${keystore}`] : []),
    '-f',
    dockerfile,
    '--target',
    'export',
    '--output',
    `type=local,dest=${outDir}`,
    context,
  ];
}

/**
 * A keystore folder inside the repository would be one `git add .` from
 * being committed.
 * @param {string} keystore absolute
 * @param {string} repoRoot absolute
 */
export function checkKeystore(keystore, repoRoot, exists = existsSync) {
  const root = repoRoot.endsWith('/') ? repoRoot : `${repoRoot}/`;
  if (keystore === repoRoot || keystore.startsWith(root)) {
    throw new Error('the keystore folder must be outside the repository');
  }
  if (!exists(join(keystore, 'keystore.properties'))) {
    throw new Error(`no keystore.properties in ${keystore}`);
  }
}

/**
 * @param {string[]} argv
 * @param {{
 *   spawn?: typeof spawnSync,
 *   mkdir?: typeof mkdir,
 *   exists?: (p: string) => boolean,
 *   cwd?: string,
 *   log?: (...args: unknown[]) => void,
 *   error?: (...args: unknown[]) => void,
 * }} [deps]
 */
export async function main(argv, deps = {}) {
  const spawn = deps.spawn ?? spawnSync;
  const mkdirImpl = deps.mkdir ?? mkdir;
  const log = deps.log ?? console.log;
  const error = deps.error ?? console.error;
  const repoRoot = deps.cwd ?? resolve(dirname(fileURLToPath(import.meta.url)), '../../..');

  let args;
  try {
    args = parseArgs(argv);
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
    error(USAGE.trim());
    return 1;
  }
  if (args.help) {
    log(USAGE.trim());
    return 0;
  }

  const keystore = args.keystore ? resolve(args.keystore) : null;
  if (keystore) {
    try {
      checkKeystore(keystore, repoRoot, deps.exists);
    } catch (err) {
      error(err instanceof Error ? err.message : String(err));
      return 1;
    }
  }

  const outDir = resolve(repoRoot, args.out);
  await mkdirImpl(outDir, { recursive: true });
  log(`memries sync APK -> ${args.out}/ (${keystore ? 'signed' : 'unsigned'})`);

  const result = spawn(
    'docker',
    buildArgs({
      dockerfile: join(repoRoot, 'docker', 'Dockerfile.apk'),
      context: join(repoRoot, 'apps', 'android'),
      outDir,
      keystore,
    }),
    { cwd: repoRoot, stdio: 'inherit' },
  );
  if (result.error) {
    error(`docker is not available (${result.error.message}).`);
    return 1;
  }
  if (result.status !== 0) return result.status ?? 1;
  if (!keystore) {
    log('');
    log('Unsigned: pass --keystore DIR for an APK Android will install.');
  }
  return 0;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  process.exit(await main(process.argv.slice(2)));
}
