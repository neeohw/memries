import { describe, expect, it } from 'vitest';
import { rotatedFit, shouldRotatePhoto } from './viewerRotation';

const landscape = { width: 1600, height: 900 };
const portrait = { width: 900, height: 1600 };
const upright = { w: 393, h: 731 };
const sideways = { w: 851, h: 277 };

describe('shouldRotatePhoto', () => {
  it('turns a landscape photo on an upright screen', () => {
    expect(shouldRotatePhoto(landscape, upright)).toBe(true);
  });

  it('turns a portrait photo on a sideways screen', () => {
    expect(shouldRotatePhoto(portrait, sideways)).toBe(true);
  });

  it('leaves a photo alone when the screen is already the right shape', () => {
    expect(shouldRotatePhoto(landscape, sideways)).toBe(false);
    expect(shouldRotatePhoto(portrait, upright)).toBe(false);
  });

  // Turning one wins a few percent of area and costs the reader a
  // reorientation, which is a bad trade.
  it('does not turn a photo that is nearly square', () => {
    expect(shouldRotatePhoto({ width: 1000, height: 900 }, upright)).toBe(false);
    expect(shouldRotatePhoto({ width: 900, height: 1000 }, sideways)).toBe(false);
  });

  it('never turns a square photo', () => {
    expect(shouldRotatePhoto({ width: 1000, height: 1000 }, upright)).toBe(false);
    expect(shouldRotatePhoto({ width: 1000, height: 1000 }, sideways)).toBe(false);
  });

  // A photo indexed before width and height were recorded, and the first
  // render before the stage has been measured.
  it('does not turn anything it cannot measure', () => {
    expect(shouldRotatePhoto(null, upright)).toBe(false);
    expect(shouldRotatePhoto({ width: 0, height: 0 }, upright)).toBe(false);
    expect(shouldRotatePhoto(landscape, { w: 0, h: 0 })).toBe(false);
  });
});

describe('rotatedFit', () => {
  // A rotated element is still measured in its unturned box, so the limits
  // have to swap for it to fill the stage once turned.
  it('swaps the stage box', () => {
    expect(rotatedFit({ w: 393, h: 731 })).toEqual({ maxWidth: 731, maxHeight: 393 });
  });
});
