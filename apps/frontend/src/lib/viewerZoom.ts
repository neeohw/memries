/**
 * Pinch-to-zoom for the open photo.
 *
 * The zoom is a transform on the photo's own centred layer: `translate(x, y)
 * scale(scale)` with the origin at the stage's centre. Every point here is in
 * screen pixels relative to that centre, so the arithmetic does not care
 * whether the picture inside is turned a quarter (see viewerRotation): the
 * layer is scaled and moved in screen coordinates either way.
 */
export type ViewerZoom = { scale: number; x: number; y: number };

export type Point = { x: number; y: number };

export const ZOOM_REST: ViewerZoom = { scale: 1, x: 0, y: 0 };

/**
 * How far a photo can be blown up. Past four times a phone screen the original
 * of a typical camera shot is already showing its own pixels.
 */
export const ZOOM_MAX = 4;

/** What a double tap zooms to. */
export const ZOOM_DOUBLE_TAP = 2.5;

/** Two taps this close together in time and space are a double tap. */
export const DOUBLE_TAP_MS = 300;
export const DOUBLE_TAP_PX = 30;

export function isZoomed(zoom: ViewerZoom): boolean {
  return zoom.scale > 1.001;
}

/**
 * Keep the photo covering the stage it is zoomed in.
 *
 * `visual` is the photo as drawn at scale 1, in screen orientation — a turned
 * photo's width and height already swapped. Along an axis where the zoomed
 * photo is narrower than the stage it stays centred; along one where it is
 * wider, it can move until its edge meets the stage's and no further, so a
 * pan never drags empty backdrop into view.
 */
export function clampZoom(
  zoom: ViewerZoom,
  visual: { width: number; height: number },
  stage: { w: number; h: number },
): ViewerZoom {
  const scale = Math.min(Math.max(zoom.scale, 1), ZOOM_MAX);
  if (scale <= 1) return ZOOM_REST;
  const maxX = Math.max(0, (visual.width * scale - stage.w) / 2);
  const maxY = Math.max(0, (visual.height * scale - stage.h) / 2);
  return {
    scale,
    x: Math.min(Math.max(zoom.x, -maxX), maxX),
    y: Math.min(Math.max(zoom.y, -maxY), maxY),
  };
}

/**
 * The zoom a pinch has reached.
 *
 * The point of the photo that was under the fingers' midpoint when the pinch
 * began stays under the midpoint as it moves, and the scale follows the
 * spread of the fingers — so the photo grows from where the fingers are, not
 * from the middle of the screen, and moving both fingers together pans.
 */
export function pinchZoom(
  start: ViewerZoom,
  from: { mid: Point; distance: number },
  to: { mid: Point; distance: number },
): ViewerZoom {
  if (from.distance <= 0) return start;
  const scale = Math.min(Math.max((start.scale * to.distance) / from.distance, 1), ZOOM_MAX);
  const ratio = scale / start.scale;
  return {
    scale,
    x: to.mid.x - (from.mid.x - start.x) * ratio,
    y: to.mid.y - (from.mid.y - start.y) * ratio,
  };
}

/**
 * A double tap: zoom in on the tapped point, or back out if already zoomed.
 */
export function doubleTapZoom(current: ViewerZoom, at: Point): ViewerZoom {
  if (isZoomed(current)) return ZOOM_REST;
  const scale = ZOOM_DOUBLE_TAP;
  return { scale, x: at.x * (1 - scale), y: at.y * (1 - scale) };
}

export function midpoint(a: Point, b: Point): Point {
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
}

export function distance(a: Point, b: Point): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}
