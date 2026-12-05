import { withBase } from './basePath';
import { thumbUrl } from './photoSrc';
import type { HistogramBucket } from './scrubberScale';
import { wallClockFromExifValue } from './takenAt';
import type { Album, Photo } from '../models/photo';
import type {
  FolderPreview,
  FolderPreviewNode,
  Me,
  Source,
  SourceInput,
  SourceType,
} from '../models/source';
import type { IndexStatus } from './indexStatus';

export type ApiPhoto = {
  _key: string;
  hash?: string;
  kind?: string;
  duration_ms?: number;
  taken_at?: string;
  taken_at_local?: string;
  dims?: { w?: number; h?: number };
  favorite?: boolean;
  /**
   * Where the file sits: the Folder's name from the admin page, and the path
   * below that Folder's root. The server reads both from the sources table on
   * the way out, so a renamed Folder relabels its photos with no reindex
   * (ADR 0013).
   */
  folder?: string;
  folder_path?: string;
};

export type ApiTimelineBucket = {
  bucket: string;
  count?: number;
};

/**
 * Month histogram for the date scrubber (ADR 0017).
 *
 * Always month granularity, whatever the timeline's own granularity selector
 * says: the scrubber's vocabulary is months and years, and `day` would return
 * thousands of rows for a library this size. One row per month is a few
 * hundred rows at most, so this is a single cheap request.
 *
 * This is the first consumer of `/api/timeline`, which ADR 0002 left unused
 * when timeline grouping moved into the SPA.
 */
export async function fetchTimelineHistogram(): Promise<HistogramBucket[]> {
  const res = await apiFetch('/api/timeline?granularity=month');
  const body = (await res.json()) as { buckets?: ApiTimelineBucket[] | null };
  return (body.buckets ?? []).map((bucket) => ({
    key: bucket.bucket,
    count: bucket.count ?? 0,
  }));
}

export type ApiAlbumView = {
  id: string;
  name: string;
  created_at: string;
  photo_count: number;
  cover_photo_id?: string;
  photo_ids: string[];
};

export type PhotosPage = {
  photos: Photo[];
  nextCursor: string | null;
};

export type PhotoFilter = {
  favorite?: boolean;
  /**
   * Upper bound on capture time, exclusive, as a `YYYY-MM-DD` date.
   *
   * It is what makes drilling into an old year cheap: the feed still pages
   * newest-first and still runs off the bottom into older photos, but it
   * *starts* at the end of the year that was clicked instead of at today
   * (ADR 0031). The bound is the year rather than the day, so the reader can
   * scroll back up through it; the timeline pages down to the photo itself.
   * Nothing newer than the bound is reachable without zooming back out,
   * which is the navigation year view is for.
   */
  to?: string;
};

export type ApiYearSummary = {
  year: string;
  count: number;
  photos: ApiPhoto[];
};

/** One year of the library, sampled: see `fetchYearSummary`. */
export type YearSummary = {
  year: string;
  /** Every photo in the year, not the number sampled. */
  count: number;
  photos: Photo[];
};

export type ApiSource = {
  id: string;
  name: string;
  type: SourceType;
  location: string;
  username?: string;
  has_password?: boolean;
  excludes?: string[];
  accept_uploads?: boolean;
  updated_at: string;
};

export function mapSource(raw: ApiSource): Source {
  return {
    id: raw.id,
    name: raw.name,
    type: raw.type,
    location: raw.location,
    username: raw.username || undefined,
    hasPassword: raw.has_password === true,
    excludes: raw.excludes ?? [],
    acceptUploads: raw.accept_uploads === true,
    updatedAt: raw.updated_at,
  };
}

type ApiPreviewNode = {
  name?: string;
  path?: string;
  photos?: number;
  total?: number;
  excluded?: string;
  children?: ApiPreviewNode[] | null;
  more?: number;
};

export type ApiFolderPreview = {
  name?: string;
  location?: string;
  photos?: number;
  skipped?: number;
  others?: number;
  folders?: number;
  truncated?: boolean;
  truncatedBy?: string;
  tree?: ApiPreviewNode | null;
};

/** The bounds a dry run reports hitting; anything else reads as unknown. */
const TRUNCATIONS = ['time', 'files', 'nodes'] as const;

function mapPreviewNode(raw: ApiPreviewNode): FolderPreviewNode {
  return {
    name: raw.name ?? '',
    path: raw.path ?? '',
    photos: raw.photos ?? 0,
    total: raw.total ?? 0,
    excluded: raw.excluded || undefined,
    children: (raw.children ?? []).map(mapPreviewNode),
    more: raw.more ?? 0,
  };
}

export function mapFolderPreview(raw: ApiFolderPreview): FolderPreview {
  return {
    name: raw.name ?? '',
    location: raw.location ?? '',
    photos: raw.photos ?? 0,
    skipped: raw.skipped ?? 0,
    others: raw.others ?? 0,
    folders: raw.folders ?? 0,
    truncated: raw.truncated === true,
    truncatedBy: TRUNCATIONS.find((bound) => bound === raw.truncatedBy) ?? '',
    tree: raw.tree ? mapPreviewNode(raw.tree) : null,
  };
}

export function sourceBody(input: SourceInput): Record<string, unknown> {
  const body: Record<string, unknown> = {
    name: input.name.trim(),
    type: input.type,
    location: input.location.trim(),
  };
  if (input.type !== 'local') {
    body.username = (input.username ?? '').trim();
    if (input.password) body.password = input.password;
  }
  // Always sent, including empty: leaving it out on an edit would be
  // indistinguishable from "no change" and make removing the last pattern
  // impossible.
  body.excludes = (input.excludes ?? []).map((p) => p.trim()).filter(Boolean);
  // Always sent, for the same reason: false is a change, not an omission.
  body.accept_uploads = input.type === 'local' && input.acceptUploads === true;
  return body;
}

/**
 * Thrown when the server refuses a request for lack of a session.
 *
 * Sign-in is a screen in this app rather than a redirect to an identity
 * provider (ADR 0032), so an unauthorized response is a value the UI reacts to
 * instead of a navigation.
 */
export class UnauthorizedError extends Error {
  constructor() {
    super('unauthorized');
    this.name = 'UnauthorizedError';
  }
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof UnauthorizedError;
}

export function wallClockFromApi(value: string | undefined): string {
  if (!value) return '';
  const fromExif = wallClockFromExifValue(value);
  if (fromExif) return fromExif;
  return value.length >= 19 ? value.slice(0, 19) : value;
}

export function mapPhoto(raw: ApiPhoto): Photo {
  const id = raw._key;
  const hash = raw.hash ?? '';
  // Anything the server does not call a video is a still: a row written
  // before video existed says nothing, and it is a photo (ADR 0029).
  const kind = raw.kind === 'video' ? 'video' : 'photo';
  return {
    id,
    hash,
    kind,
    durationMs: raw.duration_ms ?? 0,
    imageUrl: withBase(`/api/original/${encodeURIComponent(id)}`),
    thumbnailUrl: thumbUrl(id, 512, hash),
    takenAt: raw.taken_at_local || wallClockFromApi(raw.taken_at),
    width: raw.dims?.w || 1,
    height: raw.dims?.h || 1,
    favorite: raw.favorite === true,
    folder: raw.folder ?? '',
    folderPath: raw.folder_path ?? '',
    alt: kind === 'video' ? 'Video' : 'Photo',
  };
}

export function mapAlbum(raw: ApiAlbumView): Album {
  return {
    id: raw.id,
    name: raw.name,
    createdAt: raw.created_at,
    photoCount: raw.photo_count,
    coverPhotoId: raw.cover_photo_id,
    photoIds: raw.photo_ids ?? [],
  };
}

export function flattenPhotoPages(pages: Array<{ photos: Photo[] }>): Photo[] {
  const seen = new Set<string>();
  const out: Photo[] = [];
  for (const page of pages) {
    for (const photo of page.photos) {
      if (seen.has(photo.id)) continue;
      seen.add(photo.id);
      out.push(photo);
    }
  }
  return out;
}

export async function apiFetch(path: string, init?: RequestInit): Promise<Response> {
  // withBase, so the same build works at the root of a host or under a
  // sublocation of a site that is already serving something (ADR 0030).
  const res = await fetch(withBase(path), {
    credentials: 'include',
    ...init,
  });
  if (res.status === 401) {
    throw new UnauthorizedError();
  }
  if (!res.ok) {
    const text = await res.text();
    throw new Error(text || res.statusText);
  }
  return res;
}

export async function fetchIndexStatus(): Promise<IndexStatus> {
  const res = await apiFetch('/api/index/status');
  return (await res.json()) as IndexStatus;
}

export async function startIndex(): Promise<IndexStatus> {
  const res = await apiFetch('/api/index', { method: 'POST' });
  return (await res.json()) as IndexStatus;
}

/**
 * Ends the run in flight.
 *
 * The answer is the status as it stands, which still reads `running` while
 * the indexer process is putting down the frame it was on — the splash polls
 * its way to `stopped` from there (ADR 0004).
 */
/** One thing the last Index run could not read (ADR 0023). */
export type IndexFailure = {
  path: string;
  /** `file` for one photo, `source` for a whole folder that could not be
   * walked. Counted together in `failed`, but not the same news. */
  kind: 'file' | 'source';
  error: string;
  failedAt: string;
};

/**
 * What the last run could not read.
 *
 * Admin-only on the server: it names paths on the server's disk and why each
 * was refused, which is the folder configuration's business (ADR 0023).
 */
export async function fetchIndexFailures(): Promise<IndexFailure[]> {
  const res = await apiFetch('/api/index/failures');
  const body = (await res.json()) as {
    failures?: Array<{ path?: string; kind?: string; error?: string; failed_at?: string }>;
  };
  return (body.failures ?? []).map((f) => ({
    path: f.path ?? '',
    kind: f.kind === 'source' ? 'source' : 'file',
    error: f.error ?? '',
    failedAt: f.failed_at ?? '',
  }));
}

export async function stopIndex(): Promise<IndexStatus> {
  const res = await apiFetch('/api/index/stop', { method: 'POST' });
  return (await res.json()) as IndexStatus;
}

/**
 * Photos per page.
 *
 * 500 is the server's cap (`db.ClampPhotoLimit`). The scrubber can ask to jump
 * to a month that is not loaded yet, and the only way there under keyset
 * pagination is to page forward, so the page size sets how many round trips a
 * far jump costs: at 50 the oldest photo in a 12k library was ~240 requests,
 * at 500 it is ~24 (ADR 0017). Photo rows are metadata only — thumbs load
 * lazily per tile — so a page is roughly 100KB of JSON.
 */
export const PHOTO_PAGE_SIZE = 500;

export async function fetchPhotosPage(cursor?: string, filter?: PhotoFilter): Promise<PhotosPage> {
  const params = new URLSearchParams({ limit: String(PHOTO_PAGE_SIZE) });
  if (cursor) params.set('cursor', cursor);
  if (filter?.favorite === true) params.set('favorite', 'true');
  if (filter?.favorite === false) params.set('favorite', 'false');
  if (filter?.to) params.set('to', filter.to);
  const res = await apiFetch(`/api/photos?${params}`);
  const body = (await res.json()) as { photos?: ApiPhoto[]; next_cursor?: string };
  return {
    photos: (body.photos ?? []).map(mapPhoto),
    nextCursor: body.next_cursor || null,
  };
}

/**
 * Photos per month in a year summary.
 *
 * Three is a season rather than a day: one per month reads as a contact sheet
 * of Decembers, and a dozen is already a screenful per year at thumbnail
 * size, which stops being a summary (ADR 0031).
 */
export const SUMMARY_PER_MONTH = 3;

/**
 * Every year the library holds, each with a sample of its photos.
 *
 * One request for the whole library, which is the point: year view is how a
 * reader gets *to* a year, and paging the feed back twenty years to show one
 * is the wrong shape for that.
 */
export async function fetchYearSummary(perMonth = SUMMARY_PER_MONTH): Promise<YearSummary[]> {
  const res = await apiFetch(`/api/photos/summary?per_month=${perMonth}`);
  const body = (await res.json()) as { years?: ApiYearSummary[] };
  return (body.years ?? []).map((year) => ({
    year: year.year,
    count: year.count,
    photos: (year.photos ?? []).map(mapPhoto),
  }));
}

export async function setPhotoFavorite(id: string, favorite: boolean): Promise<void> {
  await apiFetch(`/api/photos/${encodeURIComponent(id)}/favorite`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ favorite }),
  });
}

export async function fetchAlbums(): Promise<Album[]> {
  const res = await apiFetch('/api/albums');
  const body = (await res.json()) as { albums?: ApiAlbumView[] };
  return (body.albums ?? []).map(mapAlbum);
}

/**
 * Favorites or unfavorites a whole selection (ADR 0018).
 *
 * The server scopes the update to the owner and refuses the batch outright if
 * any id is not theirs, so there is no partial success to reconcile here.
 */
export async function setPhotosFavorite(ids: string[], favorite: boolean): Promise<number> {
  const res = await apiFetch('/api/photos/favorite', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids, favorite }),
  });
  const body = (await res.json()) as { updated?: number };
  return body.updated ?? 0;
}

/** Adds a selection to one album. Same route as the single-photo add. */
export async function addPhotosToAlbum(albumId: string, photoIds: string[]): Promise<Album> {
  const res = await apiFetch(`/api/albums/${encodeURIComponent(albumId)}/photos`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ photo_ids: photoIds }),
  });
  return mapAlbum((await res.json()) as ApiAlbumView);
}

/**
 * Creates an album, optionally filled with a selection.
 *
 * One request rather than a create followed by an add: the server does both
 * in a transaction, so a bad id leaves no half-made album behind (ADR 0018).
 */
export async function createAlbum(name: string, photoIds?: string[]): Promise<Album> {
  const res = await apiFetch('/api/albums', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: name.trim(), photo_ids: photoIds ?? [] }),
  });
  return mapAlbum((await res.json()) as ApiAlbumView);
}

/**
 * Deletes albums, leaving their photos in the library.
 *
 * Ids travel as repeated query parameters: a DELETE body is legal but proxies
 * are allowed to drop it, and albums are few enough that a URL holds them.
 */
export async function deleteAlbums(ids: string[]): Promise<void> {
  const query = ids.map((id) => `id=${encodeURIComponent(id)}`).join('&');
  await apiFetch(`/api/albums?${query}`, { method: 'DELETE' });
}

export async function addPhotoToAlbum(albumId: string, photoId: string): Promise<Album> {
  const res = await apiFetch(`/api/albums/${encodeURIComponent(albumId)}/photos`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ photo_id: photoId }),
  });
  return mapAlbum((await res.json()) as ApiAlbumView);
}

export async function fetchAlbum(id: string): Promise<{ album: Album; photos: Photo[] }> {
  const res = await apiFetch(`/api/albums/${encodeURIComponent(id)}`);
  const body = (await res.json()) as ApiAlbumView & { photos?: ApiPhoto[] };
  return {
    album: mapAlbum(body),
    photos: (body.photos ?? []).map(mapPhoto),
  };
}

/**
 * The URL that hands an Album over as a ZIP.
 *
 * A URL rather than a fetch, because it belongs in an `href`. Fetching it
 * would pull the whole Album into the tab's memory before any of it reached
 * the disk — a few photos on a phone is already a risk and an Album can be
 * larger than the device. An anchor lets the browser stream it to a file and
 * show its own progress, and the server never has to know.
 */
export function albumDownloadUrl(albumId: string): string {
  return withBase(`/api/albums/${encodeURIComponent(albumId)}/download`);
}

export async function removePhotoFromAlbum(albumId: string, photoId: string): Promise<Album> {
  const res = await apiFetch(
    `/api/albums/${encodeURIComponent(albumId)}/photos/${encodeURIComponent(photoId)}`,
    { method: 'DELETE' },
  );
  return mapAlbum((await res.json()) as ApiAlbumView);
}

function mapMe(body: {
  email?: string;
  name?: string;
  admin?: boolean;
  locale?: string;
  logout_url?: string;
}): Me {
  return {
    email: body.email ?? '',
    name: body.name ?? '',
    admin: body.admin === true,
    locale: body.locale ?? '',
    logoutUrl: body.logout_url ?? '',
  };
}

/**
 * Records the reader's interface language on their account (ADR 0021).
 *
 * An empty locale is legal and means "follow the browser", which is how a
 * reader undoes a choice.
 */
export async function setLocale(locale: string): Promise<void> {
  await apiFetch('/api/me/locale', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ locale }),
  });
}

export async function fetchMe(): Promise<Me> {
  const res = await apiFetch('/api/me');
  return mapMe(await res.json());
}

export type SourceLibrary = { sources: Source[]; roots: string[] };

export async function fetchSources(): Promise<SourceLibrary> {
  const res = await apiFetch('/api/admin/sources');
  const body = (await res.json()) as { sources?: ApiSource[]; roots?: string[] };
  return {
    sources: (body.sources ?? []).map(mapSource),
    roots: (body.roots ?? []).filter((root) => root.trim() !== ''),
  };
}

export async function createSource(input: SourceInput): Promise<Source> {
  const res = await apiFetch('/api/admin/sources', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(sourceBody(input)),
  });
  return mapSource((await res.json()) as ApiSource);
}

export async function updateSource(id: string, input: SourceInput): Promise<Source> {
  const res = await apiFetch(`/api/admin/sources/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(sourceBody(input)),
  });
  return mapSource((await res.json()) as ApiSource);
}

export async function deleteSource(id: string): Promise<void> {
  await apiFetch(`/api/admin/sources/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export async function scanSource(id: string): Promise<void> {
  await apiFetch(`/api/admin/sources/${encodeURIComponent(id)}/scan`, { method: 'POST' });
}

/**
 * Dry run: what a scan of this unsaved form would find (ADR 0027).
 *
 * id is the folder being edited, so a blank password field can fall back to
 * the stored one, or null for a folder being added. A POST because it carries
 * the form, not because it changes anything.
 */
export async function previewSource(id: string | null, input: SourceInput): Promise<FolderPreview> {
  const path = id
    ? `/api/admin/sources/${encodeURIComponent(id)}/preview`
    : '/api/admin/sources/preview';
  const res = await apiFetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(sourceBody(input)),
  });
  return mapFolderPreview((await res.json()) as ApiFolderPreview);
}

/** A deleted item, restorable until `expiresAt` (ADR 0035). */
export interface TrashedPhoto {
  photo: Photo;
  /** Where the file was, below its Folder. */
  fromPath: string;
  trashedAt: string;
  /** Whole days until it is removed from the disk, as of the fetch. */
  daysLeft: number;
}

export interface DeleteResult {
  deleted: number;
  refused: { id: string; reason: string }[];
  days: number;
}

export async function deletePhotos(ids: string[]): Promise<DeleteResult> {
  const res = await apiFetch('/api/admin/photos/delete', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  });
  return (await res.json()) as DeleteResult;
}

/** `local` is the wall clock the timeline shows: "2024-05-04T18:30". */
export async function setPhotoDate(id: string, local: string): Promise<Photo> {
  const res = await apiFetch(`/api/admin/photos/${encodeURIComponent(id)}/date`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ taken_at_local: local }),
  });
  return mapPhoto((await res.json()) as ApiPhoto);
}

export async function fetchTrash(): Promise<TrashedPhoto[]> {
  const res = await apiFetch('/api/admin/trash');
  const body = (await res.json()) as {
    days: number;
    items: { photo: ApiPhoto; from_path: string; trashed_at: string }[];
  };
  const now = Date.now();
  return body.items.map((item) => {
    const expires = Date.parse(item.trashed_at) + body.days * 24 * 60 * 60 * 1000;
    return {
      photo: mapPhoto(item.photo),
      fromPath: item.from_path.replace(/^[^/]*\//, ''),
      trashedAt: item.trashed_at,
      daysLeft: Math.max(0, Math.ceil((expires - now) / (24 * 60 * 60 * 1000))),
    };
  });
}

export async function restorePhoto(id: string): Promise<void> {
  await apiFetch(`/api/admin/trash/${encodeURIComponent(id)}/restore`, { method: 'POST' });
}

export async function purgePhoto(id: string): Promise<void> {
  await apiFetch(`/api/admin/trash/${encodeURIComponent(id)}`, { method: 'DELETE' });
}
