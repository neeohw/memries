import { describe, expect, it } from 'vitest';
import { rotatedFit, screenTurnsPhotos, shouldRotatePhoto } from './viewerRotation';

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
