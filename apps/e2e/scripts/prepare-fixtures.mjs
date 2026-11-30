#!/usr/bin/env node
import { spawnSync } from 'node:child_process';
import { mkdir, readdir, rename, rm, unlink, utimes, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import jpeg from 'jpeg-js';

const e2eRoot = join(dirname(fileURLToPath(import.meta.url)), '..');

/**
 * One fixture folder, shared by every worker, and it has to be one.
 *
 * There was a folder per worker account, named after the email, so a scenario
 * that removed or relocated a photo could not disturb a scenario running
 * beside it (ADR 0012). That stopped working when the library became
 * server-wide (ADR 0020). Dedup is a single `idx_photos_hash` over the whole
 * catalog now rather than `(owner_id, hash)`, and these fixtures are solid
 * colours — so four copies of `july.jpg` were four identical byte streams that
 * collapsed into one Photo row pointing at whichever file the walk reached
 * first. `remove-photo` then deleted a file the catalog was not referring to,
 * and the prune scenario watched nothing happen.
 *
 * Flat, the mutation is the only copy, so a scan has to notice it. The cost is
 * that scenarios mutating fixtures cannot run beside each other, which is why
 * the desktop profile is down to one worker.
 */
const photosDir = join(e2eRoot, '.work', 'photos');
const cacheRoot = join(e2eRoot, '.work', 'cache');
const dbRoot = join(e2eRoot, '.work', 'db');
const NO_EXIF_WHEN = new Date('2023-03-15T09:00:00.000Z');

/**
 * Every fixture is a solid colour, 48x48 unless it says otherwise.
 *
 * Two say otherwise, and they are the only ones whose shape is the point.
 * `wide.jpg` and `tall.jpg` are 16:9 and 9:16, far enough from square to be
 * worth turning, which is what the viewer does when a photo's shape disagrees
 * with the screen's. At 48x48 nothing is ever turned and nothing peeks in
 * from the side, so the behaviour was unreachable from the suite: it was
 * verified by hand against throwaway files that no longer exist.
 *
 * Their dates sit inside 17-23 August 2026 deliberately. That week and that
 * month already have photos, so no new period heading appears and no new year
 * reaches the scrubber — the timeline, navigation and scrubber scenarios go
 * on asserting the same labels. What does change is the capture order, which
 * capture.feature lists in full.
 */
export const FIXTURES = [
  { file: 'path.jpg', datetime: '2026:08:31 10:00:00', rgb: [200, 48, 48] },
  { file: 'week-late.jpg', datetime: '2026:08:26 10:00:00', rgb: [220, 140, 40] },
  { file: 'yesterday.jpg', datetime: '2026:08:25 10:00:00', rgb: [200, 90, 90] },
  { file: 'week-start.jpg', datetime: '2026:08:24 10:00:00', rgb: [220, 200, 48] },
  {
    file: 'tall.jpg',
    datetime: '2026:08:21 10:00:00',
    rgb: [90, 110, 210],
    width: 900,
    height: 1600,
  },
  {
    file: 'wide.jpg',
    datetime: '2026:08:20 10:00:00',
    rgb: [210, 150, 70],
    width: 1600,
    height: 900,
  },
  // Stored landscape, tagged to display portrait. The catalog ends up holding
  // the upright 900x1600 and the thumbnail is baked that way, so only the
  // original still needs turning — the one case where the viewer's two sources
  // disagree about a photo's shape.
  {
    file: 'turned.jpg',
    datetime: '2026:08:18 10:00:00',
    rgb: [120, 190, 120],
    width: 1600,
    height: 900,
    orientation: 6,
  },
  { file: 'last-week.jpg', datetime: '2026:08:19 10:00:00', rgb: [180, 120, 40] },
  { file: 'july.jpg', datetime: '2026:07:15 10:00:00', rgb: [40, 160, 80] },
  { file: 'june.jpg', datetime: '2026:06:10 10:00:00', rgb: [48, 180, 140] },
  { file: 'spring.jpg', datetime: '2026:04:12 10:00:00', rgb: [80, 200, 120] },
  { file: 'previous-year.jpg', datetime: '2025:12:20 10:00:00', rgb: [40, 80, 200] },
  { file: 'fall.jpg', datetime: '2025:10:08 10:00:00', rgb: [200, 100, 40] },
  { file: 'no-exif.jpg', datetime: null, rgb: [140, 48, 180] },
];

function solidJpeg(r, g, b, width = 48, height = 48) {
  const data = Buffer.alloc(width * height * 4);
  for (let i = 0; i < width * height; i += 1) {
    const o = i * 4;
    data[o] = r;
    data[o + 1] = g;
    data[o + 2] = b;
    data[o + 3] = 255;
  }
  return jpeg.encode({ data, width, height }, 90).data;
}

function asciiField(tag, text, dataOffset) {
  const bytes = Buffer.from(`${text}\0`, 'ascii');
  const entry = Buffer.alloc(12);
  entry.writeUInt16LE(tag, 0);
  entry.writeUInt16LE(2, 2); // ASCII
  entry.writeUInt32LE(bytes.length, 4);
  entry.writeUInt32LE(dataOffset, 8);
  return { entry, bytes };
}

/**
 * APP1 Exif block that goexif can read (piexifjs + jpeg-js is not).
 *
 * IFD0 carries Orientation when one is asked for, and always points at an Exif
 * sub-IFD holding DateTimeOriginal. Orientation is what lets a fixture
 * disagree with its own thumbnail: the indexer bakes the rotation into the
 * thumbnails and drops the tag, while /api/original streams the file as it is,
 * tag and all, for the browser to apply. A photo stored landscape and tagged
 * to display portrait is the only way the suite can see that difference.
 *
 * Tags within an IFD must ascend, and 0x0112 sorts before 0x8769, so
 * Orientation is written first when it is there at all.
 */
function withExif(jpegBuf, datetime, orientation) {
  if (jpegBuf[0] !== 0xff || jpegBuf[1] !== 0xd8) {
    throw new Error('expected JPEG SOI');
  }
  const turned = Number.isInteger(orientation) && orientation > 1;
  const tiffHeaderSize = 8;
  const ifd0Count = turned ? 2 : 1;
  const ifd0 = tiffHeaderSize;
  const ifd0Next = ifd0 + 2 + 12 * ifd0Count;
  const exifIfd = ifd0Next + 4;
  const exifCount = 1;
  const exifNext = exifIfd + 2 + 12 * exifCount;
  const stringOffset = exifNext + 4;
  const dateField = asciiField(0x9003, datetime, stringOffset);
  const tiff = Buffer.alloc(stringOffset + dateField.bytes.length);
  tiff.write('II');
  tiff.writeUInt16LE(42, 2);
  tiff.writeUInt32LE(ifd0, 4);
  tiff.writeUInt16LE(ifd0Count, ifd0);
  let entry = ifd0 + 2;
  if (turned) {
    tiff.writeUInt16LE(0x0112, entry); // Orientation
    tiff.writeUInt16LE(3, entry + 2); // SHORT
    tiff.writeUInt32LE(1, entry + 4);
    // A SHORT lives in the low half of the four-byte value field.
    tiff.writeUInt16LE(orientation, entry + 8);
    entry += 12;
  }
  tiff.writeUInt16LE(0x8769, entry); // ExifOffset
  tiff.writeUInt16LE(4, entry + 2); // LONG
  tiff.writeUInt32LE(1, entry + 4);
  tiff.writeUInt32LE(exifIfd, entry + 8);
  tiff.writeUInt32LE(0, ifd0Next);
  tiff.writeUInt16LE(exifCount, exifIfd);
  dateField.entry.copy(tiff, exifIfd + 2);
  tiff.writeUInt32LE(0, exifNext);
  dateField.bytes.copy(tiff, stringOffset);

  const exifBody = Buffer.concat([Buffer.from('Exif\0\0', 'ascii'), tiff]);
  const app1 = Buffer.alloc(4 + exifBody.length);
  app1[0] = 0xff;
  app1[1] = 0xe1;
  app1.writeUInt16BE(2 + exifBody.length, 2);
  exifBody.copy(app1, 4);
  return Buffer.concat([jpegBuf.subarray(0, 2), app1, jpegBuf.subarray(2)]);
}

function fixtureByName(file) {
  const spec = FIXTURES.find((item) => item.file === file);
  if (!spec) {
    throw new Error(`Unknown fixture ${file}`);
  }
  return spec;
}

export async function writeFixture(spec, datetime = spec.datetime) {
  await mkdir(photosDir, { recursive: true });
  const dest = join(photosDir, spec.file);
  let body = solidJpeg(...spec.rgb, spec.width, spec.height);
  if (datetime) {
    body = withExif(body, datetime, spec.orientation);
  }
  await writeFile(dest, body);
  if (!datetime) {
    await setNoExifTimes(dest);
  }
  return dest;
}

export async function setNoExifTimes(filePath) {
  await utimes(filePath, NO_EXIF_WHEN, NO_EXIF_WHEN);
  if (process.platform !== 'win32') return;
  const escaped = filePath.replaceAll("'", "''");
  const stamp = '2023-03-15 09:00:00';
  const script = [
    `$i = Get-Item -LiteralPath '${escaped}'`,
    `$utc = [DateTime]::SpecifyKind([DateTime]'${stamp}', 'Utc')`,
    `$i.CreationTimeUtc = $utc`,
    `$i.LastWriteTimeUtc = $utc`,
  ].join('; ');
  const result = spawnSync('powershell.exe', ['-NoProfile', '-Command', script], {
    encoding: 'utf8',
  });
  if (result.status !== 0) {
    throw new Error(result.stderr || result.stdout || 'failed to set CreationTime');
  }
}

/**
 * Rebuilds the fixture folder from scratch, emptying it rather than replacing
 * it.
 *
 * The directory itself must survive, and this is not a style preference.
 * `.work/photos` is a bind mount, and Docker binds the inode, not the path:
 * delete the directory on the host and the running container keeps the old,
 * now-unreachable one. `/data/photos` then reads as empty for the rest of that
 * container's life while the host shows eleven files. A walk discovers
 * nothing, the prune concludes every Original is gone, and all eleven Photos
 * get a `deleted_at` — an empty timeline with a `complete` scan behind it.
 *
 * The per-owner layout hid this, because it only ever removed
 * `photos/<owner>/` beneath the mount point.
 */
export async function prepareFixtures() {
  await mkdir(photosDir, { recursive: true });
  for (const entry of await readdir(photosDir)) {
    await rm(join(photosDir, entry), { recursive: true, force: true });
  }
  for (const spec of FIXTURES) {
    await writeFixture(spec, spec.datetime);
  }
}

/**
 * Prepares the stack's directories and the fixtures.
 *
 * The photos go down before the stack comes up, because `stack.mjs` registers
 * the Folder pointing at them as soon as the backend answers, and creating a
 * Folder queues a scan. An empty directory at that moment means a scan that
 * finds nothing and a library that stays empty until something asks again.
 */
export async function prepareAll() {
  await mkdir(cacheRoot, { recursive: true });
  // The backend image runs as uid 1000, and Docker creates a missing
  // bind-mount directory as root. Creating it here, as the developer, keeps
  // the container able to write the SQLite catalog on Linux.
  await mkdir(dbRoot, { recursive: true });
  await prepareFixtures();
}

export async function setExif(file, datetime) {
  await writeFixture(fixtureByName(file), datetime);
}

export async function removePhoto(file) {
  await unlink(join(photosDir, file));
}

export async function relocatePhoto(from, to) {
  await rename(join(photosDir, from), join(photosDir, to));
}

const isMain =
  !!process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url;

if (isMain) {
  const [cmd, file, destOrDate, ...rest] = process.argv.slice(2);
  if (cmd === 'set-exif') {
    const datetime = [destOrDate, ...rest].filter(Boolean).join(' ');
    if (!file || !datetime) {
      console.error(
        'Usage: node scripts/prepare-fixtures.mjs set-exif <file.jpg> <YYYY:MM:DD HH:MM:SS>',
      );
      process.exit(1);
    }
    await setExif(file, datetime);
  } else if (cmd === 'remove-photo') {
    if (!file) {
      console.error('Usage: node scripts/prepare-fixtures.mjs remove-photo <file.jpg>');
      process.exit(1);
    }
    await removePhoto(file);
  } else if (cmd === 'relocate-photo') {
    if (!file || !destOrDate) {
      console.error('Usage: node scripts/prepare-fixtures.mjs relocate-photo <from.jpg> <to.jpg>');
      process.exit(1);
    }
    await relocatePhoto(file, destOrDate);
  } else if (cmd === 'prepare') {
    // The photos only. `prepare-all` also makes the cache and catalog
    // directories, which is stack-up's business and not a scenario's.
    await prepareFixtures();
  } else {
    await prepareAll();
  }
}
