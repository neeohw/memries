import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { testAlbum, testPhoto } from '../test/fixtures';

const useAlbum = vi.fn();

vi.mock('../hooks/useAlbums', () => ({
  useAlbum: (...args: unknown[]) => useAlbum(...args),
}));

import { AlbumPage } from './AlbumPage';

describe('AlbumPage', () => {
  beforeEach(() => {
    useAlbum.mockReset();
  });

  it('uses the Album name as the page heading', () => {
    useAlbum.mockReturnValue({
      isPending: false,
      isError: false,
      isSuccess: true,
      data: { album: testAlbum({ name: 'Summer', photoCount: 0, photoIds: [] }), photos: [] },
      refetch: vi.fn(),
    });
    render(<AlbumPage albumId="a1" onBack={() => {}} onOpen={() => {}} />);
    expect(screen.getByRole('heading', { level: 1, name: 'Summer' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Back to albums' })).toBeTruthy();
    expect(screen.getByRole('status')).toHaveTextContent('No photos in this album yet.');
  });

  // A link, not a button that fetches: the browser streams the archive to a
  // file. Fetching it would hold the whole Album in the tab's memory, and an
  // Album can be bigger than the phone.
  it('offers the Album as a download, as a link the browser can stream', () => {
    useAlbum.mockReturnValue({
      isPending: false,
      isError: false,
      isSuccess: true,
      data: {
        album: testAlbum({ id: 'a1', name: 'Summer', photoCount: 2, photoIds: ['p1', 'p2'] }),
        photos: [testPhoto({ id: 'p1' }), testPhoto({ id: 'p2' })],
      },
      refetch: vi.fn(),
    });
    render(<AlbumPage albumId="a1" onBack={() => {}} onOpen={() => {}} />);

    const link = screen.getByRole('link', { name: 'Download album' });
    expect(link).toHaveAttribute('href', '/api/albums/a1/download');
    // No value, so the name comes from the server's Content-Disposition.
    expect(link).toHaveAttribute('download', '');
  });

  // The server answers 404 for an Album with nothing in it, so there is
  // nothing to offer.
  it('offers no download for an empty Album', () => {
    useAlbum.mockReturnValue({
      isPending: false,
      isError: false,
      isSuccess: true,
      data: { album: testAlbum({ name: 'Empty', photoCount: 0, photoIds: [] }), photos: [] },
      refetch: vi.fn(),
    });
    render(<AlbumPage albumId="a1" onBack={() => {}} onOpen={() => {}} />);
    expect(screen.queryByRole('link', { name: 'Download album' })).toBeNull();
  });

  it('announces a failed Album load', () => {
    useAlbum.mockReturnValue({
      isPending: false,
      isError: true,
      isSuccess: false,
      data: undefined,
      refetch: vi.fn(),
    });
    render(<AlbumPage albumId="a1" onBack={() => {}} onOpen={() => {}} />);
    expect(screen.getByRole('alert')).toHaveTextContent('We could not open this album');
  });
});
