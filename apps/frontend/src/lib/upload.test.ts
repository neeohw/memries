/**
 * @vitest-environment jsdom
 *
 * jsdom for localStorage, which the saved-upload list lives in.
 */
import { afterEach, describe, expect, it } from 'vitest';
import {
  CHUNK_BYTES,
  finishedOutcome,
  isUploadable,
  runLimited,
  uploadErrorKey,
  uploadResumable,
  type Answer,
  type Transport,
} from './upload';
import { findSaved, forgetUpload, loadSaved, saveUpload } from './uploadStore';

/**
 * A server in memory that behaves like `upload.Service`: it knows how far each
 * upload got, refuses a chunk at the wrong offset with the right one, and
 * finishes on the last byte. Each request can be made to fail first.
 */
function fakeServer(size: number) {
  const calls: string[] = [];
  let received = 0;
  let known = true;
  const failNext: Answer[] = [];
  const answer = (a: Answer) => Promise.resolve(failNext.shift() ?? a);
  const transport: Transport = {
    begin: () => {
      calls.push('begin');
      received = 0;
      known = true;
      return answer({ status: 201, body: JSON.stringify({ id: 'u1', offset: 0, size }) });
    },
    status: () => {
      calls.push('status');
      return known
        ? answer({ status: 200, body: JSON.stringify({ id: 'u1', offset: received, size }) })
        : answer({ status: 404, body: 'no such upload' });
    },
    chunk: (_id, offset, data, onProgress) => {
      calls.push(`chunk ${offset}+${data.size}`);
      if (failNext.length > 0) return answer({ status: 0, body: '' });
      if (!known) return answer({ status: 404, body: '' });
      if (offset !== received) {
        return answer({ status: 409, body: JSON.stringify({ id: 'u1', offset: received, size }) });
      }
      received += data.size;
      onProgress(data.size);
      if (received === size) {
        return answer({ status: 201, body: JSON.stringify({ photo: 'p1', path: 'upload/x.jpg' }) });
      }
      return answer({ status: 200, body: JSON.stringify({ id: 'u1', offset: received, size }) });
    },
    cancel: () => {
      calls.push('cancel');
      return answer({ status: 204, body: '' });
    },
  };
  return {
    transport,
    calls,
    failNext,
    setReceived: (n: number) => (received = n),
    forget: () => (known = false),
  };
}

const file = (bytes: number) =>
  new File([new Uint8Array(bytes)], 'clip.mp4', { lastModified: 1714831800000 });
const noWait = () => Promise.resolve();

describe('resumable upload', () => {
  it('sends a large file in chunks and finishes on the last', async () => {
    const size = 2 * CHUNK_BYTES + 10;
    const server = fakeServer(size);
    const begun: string[] = [];
    const outcome = await uploadResumable(file(size), 's1', {
      transport: server.transport,
      onBegin: (id) => begun.push(id),
    });
    expect(outcome).toEqual({ kind: 'added', photo: 'p1', path: 'upload/x.jpg' });
    expect(begun).toEqual(['u1']);
    expect(server.calls).toEqual([
      'begin',
      `chunk 0+${CHUNK_BYTES}`,
      `chunk ${CHUNK_BYTES}+${CHUNK_BYTES}`,
      `chunk ${2 * CHUNK_BYTES}+10`,
    ]);
  });

  it('pauses on a dropped connection and carries on from where the server got to', async () => {
    const size = CHUNK_BYTES + 100;
    const server = fakeServer(size);
    const paused: boolean[] = [];
    let waits = 0;
    // The first chunk dies in flight, after the server kept part of it.
    const chunk = server.transport.chunk;
    let first = true;
    server.transport.chunk = (id, offset, data, onProgress, signal) => {
      if (first) {
        first = false;
        server.calls.push(`chunk ${offset}+${data.size}`);
        server.setReceived(1000);
        return Promise.resolve({ status: 0, body: '' });
      }
      return chunk(id, offset, data, onProgress, signal);
    };
    const outcome = await uploadResumable(file(size), 's1', {
      transport: server.transport,
      onPaused: (p) => paused.push(p),
      waitToRetry: () => {
        waits++;
        return Promise.resolve();
      },
    });
    expect(outcome.kind).toBe('added');
    expect(paused).toEqual([true, false]);
    expect(waits).toBe(1);
    // Asked again at 0, told 1000 by the 409, went on from 1000.
    expect(server.calls).toEqual([
      'begin',
      `chunk 0+${CHUNK_BYTES}`,
      `chunk 0+${CHUNK_BYTES}`,
      `chunk 1000+${size - 1000}`,
    ]);
  });

  it('resumes an upload from an earlier visit at the server’s offset', async () => {
    const size = 5000;
    const server = fakeServer(size);
    server.setReceived(3000);
    const outcome = await uploadResumable(file(size), 's1', {
      transport: server.transport,
      resumeId: 'u1',
    });
    expect(outcome.kind).toBe('added');
    expect(server.calls).toEqual(['status', 'chunk 3000+2000']);
  });

  it('starts over when the server no longer has the upload', async () => {
    const server = fakeServer(10);
    server.forget();
    const outcome = await uploadResumable(file(10), 's1', {
      transport: server.transport,
      resumeId: 'gone',
    });
    expect(outcome.kind).toBe('added');
    expect(server.calls).toEqual(['status', 'begin', 'chunk 0+10']);
  });

  it('starts over once when an upload expires mid-way, not for ever', async () => {
    const size = CHUNK_BYTES + 10;
    const server = fakeServer(size);
    const chunk = server.transport.chunk;
    let n = 0;
    server.transport.chunk = (id, offset, data, onProgress, signal) => {
      if (++n === 2) return Promise.resolve({ status: 404, body: '' });
      return chunk(id, offset, data, onProgress, signal);
    };
    const outcome = await uploadResumable(file(size), 's1', { transport: server.transport });
    expect(outcome.kind).toBe('added');
    expect(server.calls.filter((c) => c === 'begin')).toHaveLength(2);
  });

  it('ends on a refusal that asking again will not change', async () => {
    const server = fakeServer(10);
    server.transport.begin = () => Promise.resolve({ status: 415, body: 'not media' });
    const outcome = await uploadResumable(file(10), 's1', { transport: server.transport });
    expect(outcome).toEqual({ kind: 'failed', error: 'unsupported' });
  });

  it('stops when cancelled, and tells the server', async () => {
    const server = fakeServer(CHUNK_BYTES * 3);
    const controller = new AbortController();
    const chunk = server.transport.chunk;
    server.transport.chunk = async (...args) => {
      const answer = await chunk(...args);
      controller.abort();
      return answer;
    };
    const outcome = await uploadResumable(file(CHUNK_BYTES * 3), 's1', {
      transport: server.transport,
      signal: controller.signal,
      waitToRetry: noWait,
    });
    expect(outcome).toEqual({ kind: 'cancelled' });
    expect(server.calls.at(-1)).toBe('cancel');
  });

  it('reads a duplicate as such', () => {
    expect(finishedOutcome(200, '{"photo":"p1","duplicate":true}')).toEqual({
      kind: 'duplicate',
      photo: 'p1',
    });
    expect(finishedOutcome(200, '{"id":"u1","offset":4}')).toBeNull();
  });
});

describe('upload helpers', () => {
  it('takes exactly the extensions the indexer does, in any case', () => {
    expect(isUploadable('IMG_0001.HEIC')).toBe(true);
    expect(isUploadable('clip.mov')).toBe(true);
    expect(isUploadable('notes.txt')).toBe(false);
    expect(isUploadable('no-extension')).toBe(false);
  });

  it('names every refusal the server makes', () => {
    expect(uploadErrorKey(503)).toBe('off');
    expect(uploadErrorKey(415)).toBe('unsupported');
    expect(uploadErrorKey(413)).toBe('tooLarge');
    expect(uploadErrorKey(507)).toBe('noSpace');
    expect(uploadErrorKey(422)).toBe('unreadable');
    expect(uploadErrorKey(500)).toBe('failed');
  });

  it('runs no more than the limit at once and finishes every item', async () => {
    let running = 0;
    let peak = 0;
    const done: number[] = [];
    await runLimited([1, 2, 3, 4, 5, 6, 7], 3, async (n) => {
      running++;
      peak = Math.max(peak, running);
      await new Promise((resolve) => setTimeout(resolve, 1));
      running--;
      if (n === 4) throw new Error('one bad file');
      done.push(n);
    });
    expect(peak).toBe(3);
    expect(done.sort()).toEqual([1, 2, 3, 5, 6, 7]);
  });
});

describe('saved uploads', () => {
  afterEach(() => localStorage.clear());

  it('remembers an upload until it is forgotten, and recognises the file again', () => {
    const saved = { id: 'u1', session: 's1', name: 'clip.mp4', size: 10, lastModified: 5 };
    saveUpload(saved);
    saveUpload({ ...saved, id: 'u2', name: 'other.mp4' });
    expect(loadSaved().map((u) => u.id)).toEqual(['u1', 'u2']);
    expect(findSaved({ name: 'clip.mp4', size: 10, lastModified: 5 }, loadSaved())?.id).toBe('u1');
    // Same name, different file: not a match.
    expect(findSaved({ name: 'clip.mp4', size: 11, lastModified: 5 }, loadSaved())).toBeUndefined();
    forgetUpload('u1');
    forgetUpload('u2');
    expect(loadSaved()).toEqual([]);
  });

  it('survives storage holding something else', () => {
    localStorage.setItem('memries.uploads.pending', 'not json');
    expect(loadSaved()).toEqual([]);
  });
});
