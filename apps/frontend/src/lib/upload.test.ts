import { describe, expect, it } from 'vitest';
import { isUploadable, outcomeOf, runLimited, uploadErrorKey, uploadUrl } from './upload';

describe('upload', () => {
  it('takes exactly the extensions the indexer does, in any case', () => {
    expect(isUploadable('IMG_0001.HEIC')).toBe(true);
    expect(isUploadable('clip.mov')).toBe(true);
    expect(isUploadable('notes.txt')).toBe(false);
    expect(isUploadable('no-extension')).toBe(false);
    expect(isUploadable('raw.dng')).toBe(false);
  });

  it('puts name, size, time and session in the query', () => {
    const url = new URL(
      uploadUrl({ name: 'a b.jpg', size: 12, lastModified: 1714831800000 }, 's1'),
      'http://x',
    );
    expect(url.pathname).toBe('/api/upload');
    expect(Object.fromEntries(url.searchParams)).toEqual({
      name: 'a b.jpg',
      size: '12',
      modified: '1714831800000',
      session: 's1',
    });
  });

  it('reads added, duplicate and refused answers', () => {
    expect(outcomeOf(201, '{"photo":"p1","path":"upload/2026/05/04/a.jpg"}')).toEqual({
      kind: 'added',
      photo: 'p1',
      path: 'upload/2026/05/04/a.jpg',
    });
    expect(outcomeOf(409, '{"photo":"p1","duplicate":true}')).toEqual({
      kind: 'duplicate',
      photo: 'p1',
    });
    expect(outcomeOf(409, 'conflict')).toEqual({ kind: 'failed', error: 'failed' });
    expect(outcomeOf(413, 'too big')).toEqual({ kind: 'failed', error: 'tooLarge' });
  });

  it('names every refusal the server makes', () => {
    expect(uploadErrorKey(503)).toBe('off');
    expect(uploadErrorKey(415)).toBe('unsupported');
    expect(uploadErrorKey(507)).toBe('noSpace');
    expect(uploadErrorKey(422)).toBe('unreadable');
    expect(uploadErrorKey(0)).toBe('network');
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
