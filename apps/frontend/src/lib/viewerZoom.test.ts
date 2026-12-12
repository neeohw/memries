import { describe, expect, it } from 'vitest';
import {
  clampZoom,
  doubleTapZoom,
  isZoomed,
  pinchZoom,
  ZOOM_DOUBLE_TAP,
  ZOOM_MAX,
  ZOOM_REST,
} from './viewerZoom';

const stage = { w: 400, h: 800 };
const landscape = { width: 400, height: 300 };

describe('pinchZoom', () => {
  it('scales with the spread of the fingers', () => {
    const zoom = pinchZoom(
      ZOOM_REST,
      { mid: { x: 0, y: 0 }, distance: 100 },
      { mid: { x: 0, y: 0 }, distance: 200 },
    );
    expect(zoom).toEqual({ scale: 2, x: 0, y: 0 });
  });

  it('keeps the point under the fingers where it was', () => {
    const mid = { x: 100, y: -50 };
    const zoom = pinchZoom(ZOOM_REST, { mid, distance: 100 }, { mid, distance: 300 });
    // The content point under `mid` at scale 1 is `mid` itself; after the
    // pinch it must land on the same screen point.
    expect(zoom.x + zoom.scale * mid.x).toBeCloseTo(mid.x);
    expect(zoom.y + zoom.scale * mid.y).toBeCloseTo(mid.y);
  });

  it('pans when both fingers move together', () => {
    const start = { scale: 2, x: 0, y: 0 };
    const zoom = pinchZoom(
      start,
      { mid: { x: 0, y: 0 }, distance: 100 },
      { mid: { x: 30, y: 10 }, distance: 100 },
    );
    expect(zoom).toEqual({ scale: 2, x: 30, y: 10 });
  });

  it('never shrinks below the fitted photo or past the maximum', () => {
    const pinchedIn = pinchZoom(
      ZOOM_REST,
      { mid: { x: 0, y: 0 }, distance: 200 },
      { mid: { x: 0, y: 0 }, distance: 50 },
    );
    expect(pinchedIn.scale).toBe(1);
    const pinchedOut = pinchZoom(
      ZOOM_REST,
      { mid: { x: 0, y: 0 }, distance: 10 },
      { mid: { x: 0, y: 0 }, distance: 1000 },
    );
    expect(pinchedOut.scale).toBe(ZOOM_MAX);
  });
});

describe('clampZoom', () => {
  it('rests at scale 1 with no offset', () => {
    expect(clampZoom({ scale: 0.6, x: 40, y: 40 }, landscape, stage)).toEqual(ZOOM_REST);
  });

  it('lets the photo move only until its edge meets the stage', () => {
    // 400x300 at 2x is 800x600 on a 400x800 stage: 200px of slack each way
    // across, none down, where the photo is still shorter than the stage.
    expect(clampZoom({ scale: 2, x: 500, y: 90 }, landscape, stage)).toEqual({
      scale: 2,
      x: 200,
      y: 0,
    });
    expect(clampZoom({ scale: 2, x: -500, y: 0 }, landscape, stage).x).toBe(-200);
  });
});

describe('doubleTapZoom', () => {
  it('zooms in on the tapped point', () => {
    const at = { x: 50, y: 20 };
    const zoom = doubleTapZoom(ZOOM_REST, at);
    expect(zoom.scale).toBe(ZOOM_DOUBLE_TAP);
    expect(zoom.x + zoom.scale * at.x).toBeCloseTo(at.x);
    expect(zoom.y + zoom.scale * at.y).toBeCloseTo(at.y);
  });

  it('zooms back out when already zoomed', () => {
    expect(doubleTapZoom({ scale: 3, x: 10, y: 10 }, { x: 0, y: 0 })).toEqual(ZOOM_REST);
  });
});

describe('isZoomed', () => {
  it('treats the fitted photo as not zoomed', () => {
    expect(isZoomed(ZOOM_REST)).toBe(false);
    expect(isZoomed({ scale: 1.5, x: 0, y: 0 })).toBe(true);
  });
});
