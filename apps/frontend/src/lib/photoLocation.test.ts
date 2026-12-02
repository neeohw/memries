import { describe, expect, it } from 'vitest';
import { photoLocation } from './photoLocation';

describe('photoLocation', () => {
  it('names the Folder and the path inside it', () => {
    expect(
      photoLocation({ folder: 'NAS photos', folderPath: 'galleries/Fairphone/PXL_1.jpg' }),
    ).toBe('NAS photos · galleries/Fairphone/PXL_1.jpg');
  });

  // A row whose Folder the catalog no longer knows keeps its whole path and
  // has no name to show; one that is a Folder's own root file has no path.
  it('shows whichever half it was given', () => {
    expect(photoLocation({ folderPath: 'legacy/IMG_1.jpg' })).toBe('legacy/IMG_1.jpg');
    expect(photoLocation({ folder: 'NAS photos' })).toBe('NAS photos');
  });

  it('is empty when there is nothing to show', () => {
    expect(photoLocation(null)).toBe('');
    expect(photoLocation({})).toBe('');
    expect(photoLocation({ folder: '  ', folderPath: '  ' })).toBe('');
  });
});
