#!/usr/bin/env node
import { spawnSync } from 'node:child_process';
import {
  chmodSync,
  copyFileSync,
  cpSync,
  existsSync,
  mkdirSync,
  readdirSync,
  rmSync,
} from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const DEFAULT_OUT = 'dist/desktop';
const DEFAULT_VERSION = '0.1.0';
/** Where MSYS2's UCRT64 environment is, as its own tools name it. */
const MSYS_PREFIX = '/ucrt64';
const BINARIES = { 'memries-server': './cmd/server', 'memries-indexer': './cmd/indexer' };

const USAGE = `Usage: build-desktop [--out DIR] [--version X.Y.Z]

Build the Memries archive for the machine this runs on (ADR 0037):

  macOS    memries_<version>_macos_<arch>.tar.gz   needs: brew install vips
  Windows  memries_<version>_windows_amd64.zip     run in an MSYS2 UCRT64 shell

Both are cgo builds against libvips, which cannot be cross-compiled. Build the
frontend first: pnpm --filter @memries/frontend build

Defaults: --out ${DEFAULT_OUT} --version ${DEFAULT_VERSION}
`;

/**
 * @param {string[]} argv
 */
export function parseArgs(argv) {
  const out = { out: DEFAULT_OUT, version: DEFAULT_VERSION, help: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--help' || arg === '-h') {
      out.help = true;
      continue;
    }
    const take = () => {
      const value = argv[i + 1];
      if (!value || value.startsWith('-')) throw new Error(`missing value for ${arg}`);
      i += 1;
      return value;
    };
    if (arg === '--out') out.out = take();
    else if (arg === '--version') out.version = take();
    else throw new Error(`unknown argument: ${arg}`);
  }
  // It becomes a file name, and the same version names the .deb.
  if (!/^[0-9][0-9a-zA-Z.+~-]*$/.test(out.version)) {
    throw new Error(`--version must start with a digit: ${out.version}`);
  }
  return out;
}

/** What differs between the two archives. */
export function targetFor(platform, arch) {
  const goArch = { arm64: 'arm64', x64: 'amd64' }[arch];
  if (platform === 'darwin' && goArch) {
    return { name: `macos_${goArch}`, exe: '', ext: 'tar.gz', files: ['start.sh'], readme: 'README-macos.txt' };
  }
  // Only amd64: MSYS2's UCRT64 libraries are x86_64.
  if (platform === 'win32' && goArch === 'amd64') {
    return {
      name: 'windows_amd64',
      exe: '.exe',
      ext: 'zip',
      files: ['start.cmd', 'start.ps1'],
      readme: 'README-windows.txt',
    };
  }
  throw new Error(`no desktop package for ${platform}/${arch}; on Linux use build-deb`);
}

/** DLL names a PE file imports, from `objdump -p`. */
export function importedDlls(objdumpOutput) {
  return [...objdumpOutput.matchAll(/^\s*DLL Name: (\S+)\s*$/gm)].map((m) => m[1]);
}

/**
 * dllClosure is every DLL the roots need, directly or not, that `available`
 * has. A name it does not have is Windows' own.
 * @param {string[]} roots paths of the files to start from
 * @param {(path: string) => string[]} importsOf
 * @param {Map<string, string>} available lower-case name to path
 */
export function dllClosure(roots, importsOf, available) {
  const found = new Map();
  const queue = [...roots];
  while (queue.length > 0) {
    for (const name of importsOf(queue.pop())) {
      const key = name.toLowerCase();
      const path = available.get(key);
      if (!path || found.has(key)) continue;
      found.set(key, path);
      queue.push(path);
    }
  }
  return [...found.values()].sort();
}

/** The MSYS2 folder under share/licenses for a package. */
export function licenseDir(pkg) {
  return pkg.replace(/^mingw-w64-ucrt-x86_64-/, '');
}

/**
 * archiveCommand packs the staged folder. Windows names System32's bsdtar in
 * full: the GNU tar first on an MSYS2 PATH cannot write a zip.
 */
export function archiveCommand({ ext, file, folder, systemRoot }) {
  if (ext === 'zip') {
    return { cmd: join(systemRoot, 'System32', 'tar.exe'), args: ['-a', '-c', '-f', file, folder] };
  }
  return { cmd: 'tar', args: ['-czf', file, folder] };
}

/**
 * copyRuntime puts libvips beside the Windows binaries, which have no package
 * manager to bring it. The layout is libvips' own: it looks for its modules in
 * ../lib from the folder its DLL is in, and HEIC is one of those modules.
 */
export function copyRuntime({ prefix, stage, capture }) {
  const binDir = join(prefix, 'bin');
  const available = new Map(
    readdirSync(binDir)
      .filter((n) => n.toLowerCase().endsWith('.dll'))
      .map((n) => [n.toLowerCase(), join(binDir, n)]),
  );
  const modules = readdirSync(join(prefix, 'lib')).find((n) => n.startsWith('vips-modules-'));
  const heif = modules && join(prefix, 'lib', modules, 'vips-heif.dll');
  if (!heif || !existsSync(heif)) {
    throw new Error(`no vips-heif.dll under ${prefix}: without it no HEIC can be read`);
  }

  const importsOf = (path) => importedDlls(capture('objdump', ['-p', path]));
  const exes = Object.keys(BINARIES).map((n) => join(stage, 'bin', `${n}.exe`));
  const dlls = dllClosure([...exes, heif], importsOf, available);
  for (const path of dlls) copyFileSync(path, join(stage, 'bin', basename(path)));

  const moduleDir = join(stage, 'lib', modules);
  mkdirSync(moduleDir, { recursive: true });
  copyFileSync(heif, join(moduleDir, 'vips-heif.dll'));

  // pacman is an MSYS program: it looks files up by MSYS path, not C:\...
  const owned = [
    ...dlls.map((path) => `${MSYS_PREFIX}/bin/${basename(path)}`),
    `${MSYS_PREFIX}/lib/${modules}/vips-heif.dll`,
  ];
  const owners = capture('pacman', ['-Qqo', ...owned]).split(/\s+/).filter(Boolean);
  for (const pkg of new Set(owners)) {
    const src = join(prefix, 'share', 'licenses', licenseDir(pkg));
    if (existsSync(src)) cpSync(src, join(stage, 'licenses', licenseDir(pkg)), { recursive: true });
  }
  return dlls.length;
}

/**
 * @param {string[]} argv
 */
export async function main(argv, deps = {}) {
  const spawn = deps.spawn ?? spawnSync;
  const log = deps.log ?? console.log;
  const error = deps.error ?? console.error;
  const env = deps.env ?? process.env;
  const repoRoot = deps.cwd ?? resolve(dirname(fileURLToPath(import.meta.url)), '../../..');

  let args;
  let target;
  try {
    args = parseArgs(argv);
    if (!args.help) target = targetFor(deps.platform ?? process.platform, deps.arch ?? process.arch);
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
    error(USAGE.trim());
    return 1;
  }
  if (args.help) {
    log(USAGE.trim());
    return 0;
  }

  const www = join(repoRoot, 'apps', 'frontend', 'dist');
  if (!existsSync(join(www, 'index.html'))) {
    error('No web interface to package. Build it first: pnpm --filter @memries/frontend build');
    return 1;
  }

  const run = (cmd, cmdArgs, opts = {}) => {
    const r = spawn(cmd, cmdArgs, { stdio: 'inherit', ...opts });
    if (r.error) throw new Error(`${cmd}: ${r.error.message}`);
    if (r.status !== 0) throw new Error(`${cmd} failed with status ${r.status}`);
    return r;
  };
  const capture = (cmd, cmdArgs) =>
    run(cmd, cmdArgs, {
      stdio: ['ignore', 'pipe', 'inherit'],
      encoding: 'utf8',
      maxBuffer: 64 << 20,
    }).stdout;

  const outDir = resolve(repoRoot, args.out);
  const folder = `memries_${args.version}_${target.name}`;
  const stage = join(outDir, folder);
  try {
    rmSync(stage, { recursive: true, force: true });
    mkdirSync(join(stage, 'bin'), { recursive: true });

    for (const [name, pkg] of Object.entries(BINARIES)) {
      log(`building ${name}`);
      run(
        'go',
        ['build', '-tags', 'vips', '-trimpath', '-ldflags', '-s -w', '-o', join(stage, 'bin', name + target.exe), pkg],
        { cwd: join(repoRoot, 'apps', 'backend'), env: { ...env, CGO_ENABLED: '1' } },
      );
    }
    if (target.exe) {
      const prefix = capture('cygpath', ['-m', MSYS_PREFIX]).trim();
      log(`bundled ${copyRuntime({ prefix, stage, capture })} DLLs`);
    }

    cpSync(www, join(stage, 'www'), { recursive: true });
    const desktop = join(repoRoot, 'packaging', 'desktop');
    for (const name of ['memries.example.yaml', 'Caddyfile', ...target.files]) {
      copyFileSync(join(desktop, name), join(stage, name));
    }
    copyFileSync(join(desktop, target.readme), join(stage, 'README.txt'));
    copyFileSync(join(repoRoot, 'LICENSE'), join(stage, 'LICENSE.txt'));
    if (target.files.includes('start.sh')) chmodSync(join(stage, 'start.sh'), 0o755);

    const file = `${folder}.${target.ext}`;
    rmSync(join(outDir, file), { force: true });
    const pack = archiveCommand({
      ext: target.ext,
      file,
      folder,
      systemRoot: env.SystemRoot ?? env.SYSTEMROOT ?? 'C:\\Windows',
    });
    run(pack.cmd, pack.args, { cwd: outDir });
    log(`${args.out}/${file}`);
  } catch (err) {
    error(err instanceof Error ? err.message : String(err));
    return 1;
  }
  return 0;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  process.exit(await main(process.argv.slice(2)));
}
