/** The smallest aspect ratio worth turning a photo for. */
const WORTH_TURNING = 1.2;

/**
 * Whether the screen is one a photo may be turned on at all.
 *
 * A phone or a tablet: a screen whose reader turns the device rather than the
 * picture, and whose short edge wastes most of the glass on a photo of the
 * other shape. A desktop screen is never turned, because nothing about a
 * laptop lets the reader meet a sideways picture halfway — there the turn is
 * not an affordance, it is a photo shown wrong.
 *
 * `pointer: coarse` and `hover: none` together is that device, rather than a
 * width: a touchscreen laptop has a coarse pointer and a mouse, and a narrow
 * desktop window is still a desktop (the same pairing the stylesheet uses).
 */
export function screenTurnsPhotos(
  matchMedia: (query: string) => { matches: boolean } = (query) => window.matchMedia(query),
): boolean {
  try {
    return matchMedia('(pointer: coarse) and (hover: none)').matches;
  } catch {
    return false;
  }
}

/**
 * Whether the viewer should draw this photo turned a quarter turn.
 *
 * A landscape photo on an upright phone uses a third of the glass. Turning the
 * image rather than the screen is the deliberate choice: the page keeps
 * knowing how the phone is actually held, so the close button, the arrows and
 * the swipe directions stay where the hand expects them while only the picture
 * changes. Locking the screen orientation would take that knowledge away —
 * once locked, the page can only see the orientation it asked for.
 *
 * Only on a screen that turns photos at all, only when photo and screen
 * disagree, and only when the photo is far enough from square to gain
 * anything. Turning a 5:4 snapshot wins a few percent of area and costs the
 * reader a reorientation, so `WORTH_TURNING` holds the line at 6:5. A square
 * photo never turns, whatever the screen is doing.
 *
 * `screenTurns` is asked for rather than read here, so the caller measures the
 * device once instead of once per photo per render, and so this stays a
 * function of its arguments. There is no default: a caller that forgot it
 * would turn portrait photos sideways on every laptop in the house, which is
 * exactly the regression this parameter exists to end.
 */
export function shouldRotatePhoto(
  photo: { width?: number; height?: number } | null | undefined,
  frame: { w: number; h: number },
  screenTurns: boolean,
): boolean {
  if (!screenTurns) return false;
  const width = photo?.width ?? 0;
  const height = photo?.height ?? 0;
  if (width <= 0 || height <= 0 || frame.w <= 0 || frame.h <= 0) return false;

  const photoRatio = width / height;
  if (Math.max(photoRatio, 1 / photoRatio) < WORTH_TURNING) return false;

  return width > height !== frame.w > frame.h;
}

/**
 * The box to constrain a turned image to.
 *
 * A rotated element is laid out first and turned afterwards, so it is still
 * measured against its own unturned box: to fill the stage after the turn, the
 * limits have to be swapped. `object-contain` then keeps the photo's own
 * proportions inside whichever limit it meets first.
 */
export function rotatedFit(stage: { w: number; h: number }): {
  maxWidth: number;
  maxHeight: number;
} {
  return { maxWidth: stage.h, maxHeight: stage.w };
}

/**
 * The box the open photo is drawn in, in CSS pixels.
 *
 * The stage used to size the picture with `max-height` and `max-width` alone,
 * which caps an image and never enlarges one — so the thumbnail and the
 * original were drawn at different sizes on a wide screen. The 1024 thumb of
 * a landscape photo is 1024 wide; a laptop stage is wider than that, so the
 * thumb sat at 1024 while the original that replaced it filled the stage, and
 * the picture jumped the moment it arrived. A portrait photo hid the bug: its
 * thumb is 1024 *tall*, which no laptop stage is.
 *
 * So the box is computed from the catalog's own dimensions instead, and both
 * sources are drawn in it: the thumb is scaled up to the size the original
 * will take, which is what a placeholder is for.
 *
 * `Math.min(…, 1)` keeps the old behaviour for a photo smaller than the
 * stage: it is shown at its own size rather than enlarged past it.
 *
 * Null when there is nothing to compute from — a stage that has not been
 * measured yet, or a row with no dimensions, where `max-*` still applies.
 */
export function viewerImageBox(
  photo: { width?: number; height?: number } | null | undefined,
  stage: { w: number; h: number },
): { width: number; height: number } | null {
  const width = photo?.width ?? 0;
  const height = photo?.height ?? 0;
  // 1 is what the API mapping uses for a row that recorded no dimensions, so
  // anything under two pixels is "unknown" rather than a real photo.
  if (width < 2 || height < 2 || stage.w <= 0 || stage.h <= 0) return null;
  const scale = Math.min(stage.w / width, stage.h / height, 1);
  return { width: Math.round(width * scale), height: Math.round(height * scale) };
}
