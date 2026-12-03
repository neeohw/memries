import { withBase } from './basePath';

/**
 * Photo upload (ADR 0033): one PUT per file, the file as the raw body, three
 * in flight. The server files it under `upload/YYYY/MM/DD/` in the one Folder
 * that accepts uploads, indexes it, and adds it to the reader's "Last upload"
 * Album.
 */

/** Exactly what the indexer takes (`index.IsMedia`); anything else is refused
 * before a byte is sent. */
export const UPLOAD_EXTENSIONS = [
  '.jpg',
  '.jpeg',
  '.png',
  '.webp',
  '.gif',
  '.heic',
  '.heif',
  '.mov',
  '.mp4',
  '.m4v',
  '.webm',
] as const;

/** The file picker's `accept`: extensions rather than MIME types, because a
 * browser that does not know HEIC would otherwise grey those files out. */
export const UPLOAD_ACCEPT = UPLOAD_EXTENSIONS.join(',');

/** Files sent at once. More would only queue behind the one indexer the
 * server runs at a time, while holding the reader's upstream. */
export const UPLOAD_CONCURRENCY = 3;

export function isUploadable(name: string): boolean {
  const dot = name.lastIndexOf('.');
  if (dot < 0) return false;
  const ext = name.slice(dot).toLowerCase();
  return (UPLOAD_EXTENSIONS as readonly string[]).includes(ext);
}

/** Why a file was not added, as a key under `upload.error`. */
export type UploadErrorKey =
  'off' | 'unsupported' | 'tooLarge' | 'noSpace' | 'unreadable' | 'network' | 'failed';

/** Maps the server's refusal to what the reader is told (see `api/upload.go`). */
export function uploadErrorKey(status: number): UploadErrorKey {
  switch (status) {
    case 0:
      return 'network';
    case 503:
      return 'off';
    case 415:
      return 'unsupported';
    case 413:
      return 'tooLarge';
    case 507:
      return 'noSpace';
    case 422:
      return 'unreadable';
    default:
      return 'failed';
  }
}

export type UploadOutcome =
  | { kind: 'added'; photo: string; path: string }
  | { kind: 'duplicate'; photo: string }
  | { kind: 'failed'; error: UploadErrorKey };

/**
 * One id per batch the reader chose. The first request of a new id empties the
 * reader's "Last upload" Album, so the Album holds exactly this batch.
 */
export function newSessionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

export function uploadUrl(
  file: { name: string; size: number; lastModified: number },
  session: string,
): string {
  const params = new URLSearchParams({
    name: file.name,
    // Also in the query because a proxy may forward the body chunked and drop
    // the Content-Length (Apache does); the server holds it just as strictly.
    size: String(file.size),
    modified: String(file.lastModified || 0),
    session,
  });
  return withBase(`/api/upload?${params}`);
}

/**
 * Sends one file. XMLHttpRequest rather than fetch, because fetch reports no
 * upload progress, and a two-minute video with no progress looks hung.
 *
 * `onSent` fires when the last byte has left: from there the server is
 * indexing, which for a video's poster frame can take a while of its own.
 */
export function sendFile(
  file: File,
  session: string,
  onProgress: (fraction: number) => void,
  onSent: () => void,
): Promise<UploadOutcome> {
  return new Promise((resolve) => {
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', uploadUrl(file, session));
    xhr.withCredentials = true;
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) onProgress(event.loaded / event.total);
    };
    xhr.upload.onload = () => onSent();
    xhr.onerror = () => resolve({ kind: 'failed', error: 'network' });
    xhr.onabort = () => resolve({ kind: 'failed', error: 'network' });
    xhr.onload = () => resolve(outcomeOf(xhr.status, xhr.responseText));
    xhr.send(file);
  });
}

export function outcomeOf(status: number, body: string): UploadOutcome {
  if (status === 201 || status === 409) {
    try {
      const parsed = JSON.parse(body) as { photo?: string; path?: string; duplicate?: boolean };
      if (parsed.photo) {
        return parsed.duplicate || status === 409
          ? { kind: 'duplicate', photo: parsed.photo }
          : { kind: 'added', photo: parsed.photo, path: parsed.path ?? '' };
      }
    } catch {
      // A 409 that is not ours is a failure like any other.
    }
  }
  return { kind: 'failed', error: uploadErrorKey(status) };
}

/**
 * Runs `worker` over `items`, at most `limit` at a time, in order of start.
 * Resolves when every item has finished; a worker that throws does not stop
 * the others.
 */
export async function runLimited<T>(
  items: readonly T[],
  limit: number,
  worker: (item: T) => Promise<void>,
): Promise<void> {
  let next = 0;
  const lanes = Array.from({ length: Math.max(1, Math.min(limit, items.length)) }, async () => {
    while (next < items.length) {
      const item = items[next++];
      try {
        await worker(item);
      } catch {
        // The worker records its own failure; one bad file is not the batch.
      }
    }
  });
  await Promise.all(lanes);
}
