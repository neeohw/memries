import { act, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { createTranslator } from '../i18n/I18nProvider';
import { intlLocale } from '../i18n/locale';
import { formatCompactDate, formatTime } from '../lib/formatDate';
import { photoViewerAlt } from '../lib/photoName';
import { testPhoto } from '../test/fixtures';
import { PhotoViewer } from './PhotoViewer';

const photo = testPhoto();

describe('PhotoViewer', () => {
  it('names the dialog from TakenAt and describes the Original', () => {
    render(
      <PhotoViewer
        photos={[photo]}
        activeId={photo.id}
        origin={null}
        onClose={() => {}}
        onChange={() => {}}
        onToggleFavorite={() => {}}
        albums={[]}
        onAddToAlbum={() => {}}
        showPosition
      />,
    );
    const title = `${formatCompactDate(photo.takenAt)} · ${formatTime(photo.takenAt)}`;
    const dialog = screen.getByRole('dialog', { name: title });
    expect(dialog).toBeTruthy();
    expect(dialog).toHaveAttribute('aria-describedby', 'viewer-position');
    expect(screen.getByRole('heading', { level: 2, name: title })).toBeTruthy();
    expect(screen.getByRole('img')).toHaveAttribute(
      'alt',
      photoViewerAlt(photo, createTranslator('en'), intlLocale('en')),
    );
    expect(screen.getByRole('status')).toHaveTextContent('1 of 1');
    expect(screen.getByRole('button', { name: 'Close photo' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Add to favorites' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  // A laptop stage is landscape and every portrait photo disagrees with it, so
  // a rule meant for a phone turned them all a quarter turn on the desktop.
  // The turn belongs to a touch screen with no hover, and nothing else.
  it('turns a photo the screen is the wrong shape for on a phone only', () => {
    const upright = testPhoto({ width: 900, height: 1600 });
    const props = {
      photos: [upright],
      activeId: upright.id,
      origin: null,
      onClose: () => {},
      onChange: () => {},
      onToggleFavorite: () => {},
      albums: [],
      onAddToAlbum: () => {},
    };

    // jsdom's window is 1024x768: a landscape stage, as a laptop is.
    const { unmount } = render(<PhotoViewer {...props} />);
    expect(screen.getByRole('img').style.transform).not.toContain('rotate');
    unmount();

    // A phone: coarse pointer, no hover. Every other query keeps the answer
    // the suite's own stub gives, so reduced motion and the theme are
    // untouched.
    const real = window.matchMedia;
    const phone = vi
      .spyOn(window, 'matchMedia')
      .mockImplementation((query: string) =>
        query === '(pointer: coarse) and (hover: none)'
          ? ({ ...real(query), matches: true } as MediaQueryList)
          : real(query),
      );
    try {
      render(<PhotoViewer {...props} />);
      expect(screen.getByRole('img').style.transform).toContain('rotate(90deg)');
    } finally {
      phone.mockRestore();
    }
  });

  // "3 of 11" earns its row in an Album, where the set is finite and someone
  // chose it. In the library and in Favorites the set is the whole timeline,
  // paged as the reader moves, so the total says how much has loaded rather
  // than how many photos there are — and it costs a row of chrome between the
  // photo and the bottom of the screen.
  it('leaves out the position unless the set is one somebody chose', () => {
    const props = {
      photos: [photo, testPhoto({ id: 'second' })],
      activeId: photo.id,
      origin: null,
      onClose: () => {},
      onChange: () => {},
      onToggleFavorite: () => {},
      albums: [],
      onAddToAlbum: () => {},
    };

    const { rerender } = render(<PhotoViewer {...props} />);
    expect(screen.queryByRole('status')).toBeNull();
    // The description would otherwise point at an id that is not in the
    // document, which is worse than having none.
    expect(screen.getByRole('dialog')).not.toHaveAttribute('aria-describedby');

    rerender(<PhotoViewer {...props} showPosition />);
    expect(screen.getByRole('status')).toHaveTextContent('1 of 2');
    expect(screen.getByRole('dialog')).toHaveAttribute('aria-describedby', 'viewer-position');
  });

  // The original comes off the Source, which on a self-hosted box is a NAS at
  // the end of a wifi link; the 1024 thumb is already in the local cache and
  // served immutable. Showing the thumb first takes that round trip off the
  // critical path, so the stage is never empty while the file is fetched.
  it('shows the cached thumbnail first, then the original once it has decoded', () => {
    const loaders: { onload: (() => void) | null }[] = [];
    class CapturedImage {
      onload: (() => void) | null = null;
      #src = '';
      set src(value: string) {
        this.#src = value;
        loaders.push(this);
      }
      get src() {
        return this.#src;
      }
    }
    vi.stubGlobal('Image', CapturedImage);

    try {
      render(
        <PhotoViewer
          photos={[photo]}
          activeId={photo.id}
          origin={null}
          onClose={() => {}}
          onChange={() => {}}
          onToggleFavorite={() => {}}
          albums={[]}
          onAddToAlbum={() => {}}
        />,
      );

      const shown = () => screen.getByRole('img').getAttribute('src') ?? '';
      expect(shown()).toContain('/api/thumb/');
      expect(shown()).toContain('size=1024');

      expect(loaders).toHaveLength(1);
      act(() => loaders[0].onload?.());
      expect(shown()).toBe(photo.imageUrl);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  // A link rather than window.open, so cmd-click and middle-click work and no
  // popup blocker is involved. `noopener` matters even for our own origin: the
  // new tab would otherwise hold a handle on this one.
  it('offers the original in a new tab', () => {
    render(
      <PhotoViewer
        photos={[photo]}
        activeId={photo.id}
        origin={null}
        onClose={() => {}}
        onChange={() => {}}
        onToggleFavorite={() => {}}
        albums={[]}
        onAddToAlbum={() => {}}
      />,
    );
    const link = screen.getByRole('link', { name: 'Open the original in a new tab' });
    expect(link).toHaveAttribute('href', photo.imageUrl);
    expect(link).toHaveAttribute('target', '_blank');
    expect(link.getAttribute('rel')).toContain('noopener');
  });

  // Three icons with no words next to them. A screen reader has the
  // aria-label; a pointer needs the title, and the two should not drift.
  it('says what each action in the top row does on hover', () => {
    render(
      <PhotoViewer
        photos={[photo]}
        activeId={photo.id}
        origin={null}
        onClose={() => {}}
        onChange={() => {}}
        onToggleFavorite={() => {}}
        albums={[]}
        onAddToAlbum={() => {}}
      />,
    );
    for (const name of ['Open the original in a new tab', 'Add to album', 'Add to favorites']) {
      expect(
        screen.getByRole(name.startsWith('Open') ? 'link' : 'button', { name }),
      ).toHaveAttribute('title', name);
    }
  });
});
