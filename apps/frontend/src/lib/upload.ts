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
  | { kind: 'cancelled' }
  | { kind: 'failed'; error: UploadErrorKey };

/**
 * One id per batch the reader chose. The first request of a new id empties the
 * reader's "Last upload" Album, so the Album holds exactly this batch.
 *
 * `crypto.randomUUID` needs a secure context and the box is reached over plain
 * HTTP, so the fallback is the path that actually runs there.
 */
export function newSessionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

/**
 * Bytes per request. Small enough that a phone frozen mid-chunk loses little
 * (and the server keeps whatever part of a chunk did arrive), large enough
 * that a two-gigabyte video is five hundred requests rather than thousands.
 */
export const CHUNK_BYTES = 4 << 20;

/** What came back from one request: the status, 0 when no answer arrived. */
export type Answer = { status: number; body: string };

/** The four requests of a resumable upload (ADR 0033); swapped in tests. */
export type Transport = {
  begin: (file: File, session: string) => Promise<Answer>;
  status: (id: string) => Promise<Answer>;
  chunk: (
    id: string,
    offset: number,
    data: Blob,
    onProgress: (sent: number) => void,
    signal?: AbortSignal,
  ) => Promise<Answer>;
  cancel: (id: string) => Promise<Answer>;
};

export type UploadHooks = {
  transport?: Transport;
  /** An id the server already holds for this file, from an earlier visit. */
  resumeId?: string;
  /** The server has an id for this file: save it, so a killed tab can resume. */
  onBegin?: (id: string) => void;
  /** Share of the file the server holds, 0..1. */
  onProgress?: (fraction: number) => void;
  /** Every byte is in; the server is filing and indexing it. */
  onSent?: () => void;
  /** No answer: waiting to try again (true), or going again (false). */
  onPaused?: (paused: boolean) => void;
  /** Resolves when it is worth trying again; `waitForRetry` in the browser. */
  waitToRetry?: (attempt: number) => Promise<void>;
  signal?: AbortSignal;
};

/**
 * Statuses worth asking again: no answer at all, or a proxy saying the server
 * behind it is away — a restart of the box looks like this for a few seconds.
 */
function retryable(status: number): boolean {
  return status === 0 || status === 408 || status === 502 || status === 504;
}

function parse<T>(body: string): T | null {
  try {
    return JSON.parse(body) as T;
  } catch {
    return null;
  }
}

/** The finished file, from a 200 or 201 that names a photo. */
export function finishedOutcome(status: number, body: string): UploadOutcome | null {
  if (status !== 200 && status !== 201) return null;
  const parsed = parse<{ photo?: string; path?: string; duplicate?: boolean }>(body);
  if (!parsed?.photo) return null;
  return parsed.duplicate
    ? { kind: 'duplicate', photo: parsed.photo }
    : { kind: 'added', photo: parsed.photo, path: parsed.path ?? '' };
}

/**
 * Uploads one file in chunks, carrying on through anything short of a refusal.
 *
 * A dropped connection or a frozen tab is a pause, not a failure: it waits,
 * asks the server how far it got, and continues from there. Only an answer
 * that will not change by asking again — not media, too large, no space,
 * uploads off — ends it.
 */
export async function uploadResumable(
  file: File,
  session: string,
  hooks: UploadHooks = {},
): Promise<UploadOutcome> {
  const transport = hooks.transport ?? xhrTransport;
  const wait = hooks.waitToRetry ?? waitForRetry;
  const { signal } = hooks;
  let attempt = 0;

  // Asks until there is an answer, pausing in between.
  const ask = async (request: () => Promise<Answer>): Promise<Answer | null> => {
    for (;;) {
      if (signal?.aborted) return null;
      const answer = await request();
      if (signal?.aborted) return null;
      if (!retryable(answer.status)) {
        if (attempt > 0) hooks.onPaused?.(false);
        attempt = 0;
        return answer;
      }
      hooks.onPaused?.(true);
      await wait(attempt++);
    }
  };
  const cancelled = async (id: string | undefined): Promise<UploadOutcome> => {
    if (id) await transport.cancel(id).catch(() => undefined);
    return { kind: 'cancelled' };
  };

  let id = hooks.resumeId;
  let offset = 0;
  let restarts = 0;
  let needStatus = id !== undefined;
  for (;;) {
    if (id === undefined) {
      const answer = await ask(() => transport.begin(file, session));
      if (!answer) return cancelled(undefined);
      const begun =
        answer.status === 201 ? parse<{ id?: string; offset?: number }>(answer.body) : null;
      if (!begun?.id) return { kind: 'failed', error: uploadErrorKey(answer.status) };
      id = begun.id;
      offset = begun.offset ?? 0;
      hooks.onBegin?.(id);
    } else if (needStatus) {
      needStatus = false;
      const answer = await ask(() => transport.status(id as string));
      if (!answer) return cancelled(id);
      const known = answer.status === 200 ? parse<{ offset?: number }>(answer.body) : null;
      if (known) {
        offset = known.offset ?? 0;
      } else if (answer.status === 404) {
        // Finished, expired or never there: start the file again.
        id = undefined;
        continue;
      } else {
        return { kind: 'failed', error: uploadErrorKey(answer.status) };
      }
    }

    hooks.onProgress?.(file.size > 0 ? offset / file.size : 0);
    const current = id as string;
    const start = offset;
    const end = Math.min(start + CHUNK_BYTES, file.size);
    const answer = await ask(() =>
      transport.chunk(
        current,
        start,
        file.slice(start, end),
        (sent) => {
          hooks.onProgress?.(file.size > 0 ? (start + sent) / file.size : 1);
          if (start + sent >= file.size) hooks.onSent?.();
        },
        signal,
      ),
    );
    if (!answer) return cancelled(current);

    const done = finishedOutcome(answer.status, answer.body);
    if (done) return done;
    const position = parse<{ offset?: number }>(answer.body);
    if ((answer.status === 200 || answer.status === 409) && typeof position?.offset === 'number') {
      // 200: the chunk is in. 409: the server is elsewhere — part of an
      // earlier chunk arrived before the connection went — so go from there.
      offset = position.offset;
      continue;
    }
    if (answer.status === 404 && restarts++ === 0) {
      // Expired while the phone slept: once more from the beginning.
      id = undefined;
      offset = 0;
      continue;
    }
    return { kind: 'failed', error: uploadErrorKey(answer.status) };
  }
}

/**
 * Waits before asking again: longer each time, up to half a minute, and no
 * longer than it takes the tab to come back to the front or the network to
 * return — which is when a frozen upload is most likely to succeed.
 */
export function waitForRetry(attempt: number): Promise<void> {
  const delay = Math.min(30_000, 1000 * 2 ** Math.min(attempt, 5));
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(timer);
      window.removeEventListener('online', done);
      document.removeEventListener('visibilitychange', onVisible);
      resolve();
    };
    const onVisible = () => {
      if (document.visibilityState === 'visible') done();
    };
    const timer = setTimeout(done, delay);
    window.addEventListener('online', done);
    document.addEventListener('visibilitychange', onVisible);
  });
}

function request(
  method: string,
  path: string,
  body?: XMLHttpRequestBodyInit,
  init: {
    contentType?: string;
    onProgress?: (sent: number) => void;
    signal?: AbortSignal;
  } = {},
): Promise<Answer> {
  return new Promise((resolve) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, withBase(path));
    xhr.withCredentials = true;
    if (init.contentType) xhr.setRequestHeader('Content-Type', init.contentType);
    if (init.onProgress) {
      const report = init.onProgress;
      xhr.upload.onprogress = (event) => report(event.loaded);
    }
    const fail = () => resolve({ status: 0, body: '' });
    xhr.onerror = fail;
    xhr.onabort = fail;
    xhr.ontimeout = fail;
    xhr.onload = () => resolve({ status: xhr.status, body: xhr.responseText });
    init.signal?.addEventListener('abort', () => xhr.abort(), { once: true });
    xhr.send(body ?? null);
  });
}

/**
 * XMLHttpRequest rather than fetch, because fetch reports no upload progress,
 * and a chunk that shows none looks hung on a slow phone connection.
 */
export const xhrTransport: Transport = {
  begin: (file, session) =>
    request(
      'POST',
      '/api/uploads',
      JSON.stringify({
        name: file.name,
        size: file.size,
        modified: file.lastModified || 0,
        session,
      }),
      { contentType: 'application/json' },
    ),
  status: (id) => request('GET', `/api/uploads/${encodeURIComponent(id)}`),
  chunk: (id, offset, data, onProgress, signal) =>
    request(
      'PATCH',
      // length as well as Content-Length: Apache forwards bodies chunked and
      // the length is gone by the time the server reads it.
      `/api/uploads/${encodeURIComponent(id)}?offset=${offset}&length=${data.size}`,
      data,
      { contentType: 'application/octet-stream', onProgress, signal },
    ),
  cancel: (id) => request('DELETE', `/api/uploads/${encodeURIComponent(id)}`),
};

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
