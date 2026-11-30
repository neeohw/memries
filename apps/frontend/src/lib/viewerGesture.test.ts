import { describe, expect, it } from 'vitest';
import { resolveViewerGesture, VIEWER_SWIPE_PX } from './viewerGesture';

describe('resolveViewerGesture', () => {
  it('advances on a left swipe past the threshold', () => {
    expect(resolveViewerGesture(-(VIEWER_SWIPE_PX + 1), 0)).toBe('next');
  });

  it('goes back on a right swipe past the threshold', () => {
    expect(resolveViewerGesture(VIEWER_SWIPE_PX, 4)).toBe('prev');
  });

  it('snaps back on a short drag', () => {
    expect(resolveViewerGesture(-20, 8)).toBe('snap');
    expect(resolveViewerGesture(4, 40)).toBe('snap');
  });

  // Dragging down used to throw the photo away, which was too easy to do by
  // accident on a screen where nothing scrolls. The X is the way out now.
  it('does nothing on a downward drag, however far it goes', () => {
    expect(resolveViewerGesture(0, 200)).toBe('snap');
    expect(resolveViewerGesture(30, 300)).toBe('snap');
  });

  // A thumb that wanders downhill was not asking for the next photo.
  it('ignores a drag that travels further down than across', () => {
    expect(resolveViewerGesture(60, 120)).toBe('snap');
  });
});
