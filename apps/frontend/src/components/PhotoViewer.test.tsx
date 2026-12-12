import { act, fireEvent, render, screen } from '@testing-library/react';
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

  // The thumbnail and the original are drawn in the same box, so the picture
  // does not jump when the original arrives. `max-width` alone never enlarged
  // an image, so on a laptop the 1024 thumb of a landscape photo sat at 1024
  // wide while the original filled the stage.
  it('draws the photo in the box its own dimensions earn', () => {
    const rect = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue({
      width: 1400,
      height: 760,
      top: 0,
      left: 0,
      bottom: 760,
      right: 1400,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);
    try {
      const landscape = testPhoto({ width: 4000, height: 3000 });
      render(
        <PhotoViewer
          photos={[landscape]}
          activeId={landscape.id}
          origin={null}
          onClose={() => {}}
          onChange={() => {}}
          onToggleFavorite={() => {}}
          albums={[]}
          onAddToAlbum={() => {}}
        />,
      );
      const img = screen.getByRole('img');
      // The stage height binds: 760 tall, and the width that keeps 4:3.
      expect(img.style.width).toBe('1013px');
      expect(img.style.height).toBe('760px');
    } finally {
      rect.mockRestore();
    }
  });

  // Which file this is, for a reader who wants to find it on disk: the
  // indexed Folder's name and the path below its root. In the DOM whenever
  // the server sent one — the stylesheet is what keeps it to a hover, so a
  // phone is not given a caption over every photo (ADR 0013).
  it("names the file's Folder and the path inside it", () => {
    const props = {
      activeId: 'p1',
      origin: null,
      onClose: () => {},
      onChange: () => {},
      onToggleFavorite: () => {},
      albums: [],
      onAddToAlbum: () => {},
    };
    const filed = testPhoto({
      folder: 'NAS photos',
      folderPath: 'galleries/Fairphone/PXL_1.jpg',
    });

    const { rerender } = render(<PhotoViewer {...props} photos={[filed]} />);
    const caption = document.querySelector('[data-viewer-location]');
    expect(caption).toHaveTextContent('NAS photos · galleries/Fairphone/PXL_1.jpg');
    // The whole path, for one the pill had to truncate.
    expect(caption).toHaveAttribute('title', 'NAS photos · galleries/Fairphone/PXL_1.jpg');

    // A row from before Folders existed has nothing to say, and says nothing
    // rather than showing an empty pill over the photo.
    rerender(<PhotoViewer {...props} photos={[testPhoto()]} />);
    expect(document.querySelector('[data-viewer-location]')).toBeNull();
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

  // A turned image is laid out unturned, so its width runs along the stage's
  // height. The `max-w-full` cap measured it against the stage's width
  // instead, and a landscape photo on an upright phone was letterboxed down
  // to a fraction of the glass.
  it('fills an upright phone with a turned landscape photo', () => {
    const wide = testPhoto({ width: 1600, height: 900 });
    const real = window.matchMedia;
    const phone = vi
      .spyOn(window, 'matchMedia')
      .mockImplementation((query: string) =>
        query === '(pointer: coarse) and (hover: none)'
          ? ({ ...real(query), matches: true } as MediaQueryList)
          : real(query),
      );
    // Every element measures as an upright phone's stage.
    const rect = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(0, 0, 400, 700));
    try {
      render(
        <PhotoViewer
          photos={[wide]}
          activeId={wide.id}
          origin={null}
          onClose={() => {}}
          onChange={() => {}}
          onToggleFavorite={() => {}}
          albums={[]}
          onAddToAlbum={() => {}}
        />,
      );
      const img = screen.getByRole('img');
      expect(img.style.transform).toContain('rotate(90deg)');
      // 1600x900 into the swapped 700x400 stage: 700 wide before the turn,
      // which only fits because the 400px-wide cap is lifted.
      expect(img.style.width).toBe('700px');
      expect(img.style.maxWidth).toBe('none');
      expect(img.style.maxHeight).toBe('none');
    } finally {
      rect.mockRestore();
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

  // Two fingers zoom the photo; one finger then moves around inside it rather
  // than swiping to the next photo, which is what it does at rest.
  it('pinches to zoom and pans a zoomed photo instead of swiping', () => {
    const second = testPhoto({ id: 'second' });
    const onChange = vi.fn();
    const { container } = render(
      <PhotoViewer
        photos={[photo, second]}
        activeId={photo.id}
        origin={null}
        onClose={() => {}}
        onChange={onChange}
        onToggleFavorite={() => {}}
        albums={[]}
        onAddToAlbum={() => {}}
      />,
    );
    const stage = container.querySelector<HTMLElement>('[data-viewer-stage]')!;
    stage.setPointerCapture = vi.fn();

    fireEvent.pointerDown(stage, { pointerId: 1, clientX: 100, clientY: 300 });
    fireEvent.pointerDown(stage, { pointerId: 2, clientX: 200, clientY: 300 });
    fireEvent.pointerMove(stage, { pointerId: 2, clientX: 300, clientY: 300 });
    expect(stage).toHaveAttribute('data-viewer-zoom', '2.00');
    fireEvent.pointerUp(stage, { pointerId: 2, clientX: 300, clientY: 300 });
    fireEvent.pointerUp(stage, { pointerId: 1, clientX: 100, clientY: 300 });

    fireEvent.pointerDown(stage, { pointerId: 3, clientX: 400, clientY: 300 });
    fireEvent.pointerMove(stage, { pointerId: 3, clientX: 100, clientY: 300 });
    fireEvent.pointerUp(stage, { pointerId: 3, clientX: 100, clientY: 300 });
    expect(onChange).not.toHaveBeenCalled();
    expect(stage).toHaveAttribute('data-viewer-zoom', '2.00');
  });
});
