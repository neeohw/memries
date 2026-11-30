/**
 * Fullscreen, for the one place it is worth asking: a photo on a phone.
 *
 * The browser only grants it from a user gesture, which rules out reacting to
 * a rotation — `orientationchange` and `resize` carry no activation, so a
 * request from either is refused. The tap that opens a photo does carry it,
 * which is why that is where this is called from.
 *
 * Every call is a no-op rather than an error where it is unavailable: iPhone
 * Safari allows fullscreen on video elements only, and a refused request
 * rejects a promise that nothing is waiting on. A viewer that opens without
 * fullscreen is the normal case, not a failure.
 */

type FullscreenElement = HTMLElement & {
  webkitRequestFullscreen?: () => Promise<void> | void;
};

type FullscreenDocument = Document & {
  webkitFullscreenElement?: Element | null;
  webkitExitFullscreen?: () => Promise<void> | void;
};

/**
 * Whether opening a photo should take the whole screen.
 *
 * A coarse pointer, which is a touch screen: on a desktop, clicking a photo
 * and losing the window chrome would be a surprise nobody asked for, and the
 * address bar there costs nothing worth reclaiming.
 */
export function wantsFullscreenViewer(
  matchMedia: (query: string) => { matches: boolean } = (query) => window.matchMedia(query),
): boolean {
  try {
    return matchMedia('(pointer: coarse)').matches;
  } catch {
    return false;
  }
}

/** Called straight from the gesture handler; anything later is refused. */
export function enterFullscreen(element?: HTMLElement): void {
  if (typeof document === 'undefined') return;
  const target = (element ?? document.documentElement) as FullscreenElement;
  const request = target.requestFullscreen ?? target.webkitRequestFullscreen;
  if (typeof request !== 'function') return;
  try {
    void Promise.resolve(request.call(target)).catch(() => {});
  } catch {
    // Synchronous throw on an older engine; the viewer opens windowed.
  }
}

export function exitFullscreen(): void {
  if (typeof document === 'undefined') return;
  const doc = document as FullscreenDocument;
  // Nothing to leave if the reader already left it with a system gesture.
  if (!doc.fullscreenElement && !doc.webkitFullscreenElement) return;
  const exit = doc.exitFullscreen ?? doc.webkitExitFullscreen;
  if (typeof exit !== 'function') return;
  try {
    void Promise.resolve(exit.call(doc)).catch(() => {});
  } catch {
    // Same: leaving is best-effort.
  }
}
