/** The smallest aspect ratio worth turning a photo for. */
const WORTH_TURNING = 1.2;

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
 * Only when the two disagree, and only when the photo is far enough from
 * square to gain anything. Turning a 5:4 snapshot wins a few percent of area
 * and costs the reader a reorientation, so `WORTH_TURNING` holds the line at
 * 6:5. A square photo never turns, whatever the screen is doing.
 */
export function shouldRotatePhoto(
  photo: { width?: number; height?: number } | null | undefined,
  frame: { w: number; h: number },
): boolean {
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
