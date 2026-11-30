export const VIEWER_SWIPE_PX = 56;

export type ViewerGesture = 'next' | 'prev' | 'snap';

/**
 * What a drag across the viewer meant.
 *
 * Sideways only. A downward drag used to close the viewer, and it was too easy
 * to do by accident: the photo is the whole screen, nothing in here scrolls,
 * and a thumb travelling anywhere but along the long edge would throw the
 * picture away. The close button is the way out, and it is always on screen.
 *
 * `dy` still decides nothing by itself, but it is still read: a drag that
 * travels further down than across was not a swipe, and treating it as one is
 * how a hesitant thumb skips a photo.
 */
export function resolveViewerGesture(dx: number, dy: number): ViewerGesture {
  const ax = Math.abs(dx);
  const ay = Math.abs(dy);
  if (ax > ay && ax >= VIEWER_SWIPE_PX) return dx > 0 ? 'prev' : 'next';
  return 'snap';
}
