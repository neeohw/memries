import { describe, expect, it } from 'vitest';
import { rotatedFit, screenTurnsPhotos, shouldRotatePhoto, viewerImageBox } from './viewerRotation';

const landscape = { width: 1600, height: 900 };
const portrait = { width: 900, height: 1600 };
const upright = { w: 393, h: 731 };
const sideways = { w: 851, h: 277 };
/** A phone or a tablet, which is the only screen that turns a photo. */
const PHONE = true;
const DESKTOP = false;

describe('shouldRotatePhoto', () => {
  it('turns a landscape photo on an upright screen', () => {
    expect(shouldRotatePhoto(landscape, upright, PHONE)).toBe(true);
  });

  it('turns a portrait photo on a sideways screen', () => {
    expect(shouldRotatePhoto(portrait, sideways, PHONE)).toBe(true);
  });

  it('leaves a photo alone when the screen is already the right shape', () => {
    expect(shouldRotatePhoto(landscape, sideways, PHONE)).toBe(false);
    expect(shouldRotatePhoto(portrait, upright, PHONE)).toBe(false);
  });

  // Turning one wins a few percent of area and costs the reader a
  // reorientation, which is a bad trade.
  it('does not turn a photo that is nearly square', () => {
    expect(shouldRotatePhoto({ width: 1000, height: 900 }, upright, PHONE)).toBe(false);
    expect(shouldRotatePhoto({ width: 900, height: 1000 }, sideways, PHONE)).toBe(false);
  });

  it('never turns a square photo', () => {
    expect(shouldRotatePhoto({ width: 1000, height: 1000 }, upright, PHONE)).toBe(false);
    expect(shouldRotatePhoto({ width: 1000, height: 1000 }, sideways, PHONE)).toBe(false);
  });

  // The regression this parameter exists to end: a laptop stage is landscape,
  // every portrait photo disagrees with it, and the viewer turned them all
  // sideways. A desktop shows a photo the way up it was shot, full stop.
  it('never turns anything on a desktop screen', () => {
    expect(shouldRotatePhoto(portrait, { w: 1512, h: 900 }, DESKTOP)).toBe(false);
    expect(shouldRotatePhoto(landscape, upright, DESKTOP)).toBe(false);
    expect(shouldRotatePhoto(portrait, sideways, DESKTOP)).toBe(false);
  });

  // A photo indexed before width and height were recorded, and the first
  // render before the stage has been measured.
  it('does not turn anything it cannot measure', () => {
    expect(shouldRotatePhoto(null, upright, PHONE)).toBe(false);
    expect(shouldRotatePhoto({ width: 0, height: 0 }, upright, PHONE)).toBe(false);
    expect(shouldRotatePhoto(landscape, { w: 0, h: 0 }, PHONE)).toBe(false);
  });
});

describe('rotatedFit', () => {
  // A rotated element is still measured in its unturned box, so the limits
  // have to swap for it to fill the stage once turned.
  it('swaps the stage box', () => {
    expect(rotatedFit({ w: 393, h: 731 })).toEqual({ maxWidth: 731, maxHeight: 393 });
  });
});

describe('screenTurnsPhotos', () => {
  // A phone and a tablet: coarse pointer, nothing to hover with.
  it('is a touch screen with no hover', () => {
    expect(screenTurnsPhotos(() => ({ matches: true }))).toBe(true);
    expect(screenTurnsPhotos(() => ({ matches: false }))).toBe(false);
  });

  it('asks for a coarse pointer and no hover together', () => {
    const asked: string[] = [];
    screenTurnsPhotos((query) => {
      asked.push(query);
      return { matches: false };
    });
    expect(asked).toEqual(['(pointer: coarse) and (hover: none)']);
  });

  // A touchscreen laptop has a coarse pointer and a mouse, so the pointer
  // alone would turn photos on exactly the machine this bug was reported on.
  it('is not a laptop with a touch screen', () => {
    const laptop = (query: string) => ({ matches: query === '(pointer: coarse)' });
    expect(screenTurnsPhotos(laptop)).toBe(false);
  });

  it('is no on an engine without matchMedia', () => {
    expect(
      screenTurnsPhotos(() => {
        throw new Error('no matchMedia');
      }),
    ).toBe(false);
  });
});

describe('viewerImageBox', () => {
  // The bug: `max-width` caps an image and never enlarges one, so on a laptop
  // the 1024 thumb of a landscape photo sat at 1024 wide while the original
  // that replaced it filled the stage. Both get the original's box now.
  it('is the size the original will be drawn at, thumb or not', () => {
    const stage = { w: 1400, h: 760 };
    expect(viewerImageBox({ width: 4000, height: 3000 }, stage)).toEqual({
      width: 1013,
      height: 760,
    });
    // Wider than the stage: the width binds instead of the height.
    expect(viewerImageBox({ width: 4000, height: 1000 }, stage)).toEqual({
      width: 1400,
      height: 350,
    });
  });

  // A photo smaller than the stage keeps its own size, as it always has:
  // enlarging a small original past its pixels is not what this fixes.
  it('never enlarges a photo past its own size', () => {
    expect(viewerImageBox({ width: 400, height: 300 }, { w: 1400, h: 760 })).toEqual({
      width: 400,
      height: 300,
    });
  });

  // The first render, before the stage has been measured, and a row indexed
  // before dimensions were recorded — where the API mapping sends 1.
  it('has no box without something to compute from', () => {
    expect(viewerImageBox({ width: 4000, height: 3000 }, { w: 0, h: 0 })).toBeNull();
    expect(viewerImageBox({ width: 1, height: 1 }, { w: 1400, h: 760 })).toBeNull();
    expect(viewerImageBox(null, { w: 1400, h: 760 })).toBeNull();
  });
});
