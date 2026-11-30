/**
 * @vitest-environment jsdom
 *
 * Fullscreen is a document-level API, and the config only puts .tsx files
 * in jsdom.
 */
import { describe, expect, it, vi } from 'vitest';
import { enterFullscreen, exitFullscreen, wantsFullscreenViewer } from './fullscreen';

describe('wantsFullscreenViewer', () => {
  it('asks for it on a touch screen', () => {
    expect(wantsFullscreenViewer(() => ({ matches: true }))).toBe(true);
  });

  // Clicking a photo on a desktop and losing the window chrome would be a
  // surprise nobody asked for.
  it('leaves a desktop alone', () => {
    expect(wantsFullscreenViewer(() => ({ matches: false }))).toBe(false);
  });

  it('treats an engine without matchMedia as no', () => {
    expect(
      wantsFullscreenViewer(() => {
        throw new Error('no matchMedia');
      }),
    ).toBe(false);
  });
});

describe('enterFullscreen', () => {
  it('asks the element it is given', () => {
    const requestFullscreen = vi.fn(() => Promise.resolve());
    const element = { requestFullscreen } as unknown as HTMLElement;
    enterFullscreen(element);
    expect(requestFullscreen).toHaveBeenCalledOnce();
  });

  // A refused request rejects a promise nothing is waiting on, and a viewer
  // that opens windowed is the normal case rather than a failure.
  it('swallows a refusal', () => {
    const element = {
      requestFullscreen: () => Promise.reject(new Error('gesture required')),
    } as unknown as HTMLElement;
    expect(() => enterFullscreen(element)).not.toThrow();
  });

  // iPhone Safari allows fullscreen on video elements only.
  it('does nothing where the API is absent', () => {
    expect(() => enterFullscreen({} as HTMLElement)).not.toThrow();
  });
});

describe('exitFullscreen', () => {
  it('does not try to leave when nothing is fullscreen', () => {
    const exit = vi.fn(() => Promise.resolve());
    const doc = document as unknown as Record<string, unknown>;
    doc.exitFullscreen = exit;
    doc.fullscreenElement = null;
    exitFullscreen();
    expect(exit).not.toHaveBeenCalled();
  });

  it('leaves when something is', () => {
    const exit = vi.fn(() => Promise.resolve());
    const doc = document as unknown as Record<string, unknown>;
    doc.exitFullscreen = exit;
    doc.fullscreenElement = document.body;
    exitFullscreen();
    expect(exit).toHaveBeenCalledOnce();
    doc.fullscreenElement = null;
  });
});
