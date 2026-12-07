import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { testPhoto } from '../test/fixtures';
import { ConfirmDeleteDialog, DateDialog } from './EditDialogs';
import { PhotoViewer } from './PhotoViewer';
import { SelectionToolbar } from './SelectionToolbar';
import { TrashCard, TrashPage } from './TrashView';

describe('admin edits (ADR 0035)', () => {
  it('asks before deleting, counting the photos and naming the way back', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    render(
      <ConfirmDeleteDialog
        count={3}
        days={60}
        busy={false}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    expect(screen.getByRole('dialog', { name: 'Delete 3 photos?' })).toHaveTextContent('60 days');
    // Cancel is where focus lands: Enter on an open dialog keeps the photos.
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(onCancel).toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect(onConfirm).toHaveBeenCalled();
  });

  it('names videos as videos, and a mix as both', () => {
    const props = { days: 60, busy: false, onConfirm: () => {}, onCancel: () => {} };
    const { rerender } = render(<ConfirmDeleteDialog {...props} count={1} kind="video" />);
    expect(screen.getByRole('dialog', { name: 'Delete this video?' })).toBeInTheDocument();
    rerender(<ConfirmDeleteDialog {...props} count={2} kind="mixed" />);
    expect(screen.getByRole('dialog', { name: 'Delete 2 photos and videos?' })).toBeInTheDocument();
  });

  it('edits the date to the minute, starting from the current one', () => {
    const onSave = vi.fn();
    render(
      <DateDialog takenAt="2024-05-04T18:30:12" busy={false} onSave={onSave} onCancel={() => {}} />,
    );
    const field = screen.getByLabelText('Date and time');
    expect(field).toHaveValue('2024-05-04T18:30');
    fireEvent.change(field, { target: { value: '2023-12-31T23:59' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onSave).toHaveBeenCalledWith('2023-12-31T23:59');
  });

  it('offers the viewer’s date and delete buttons only when given them', () => {
    const photo = testPhoto();
    const props = {
      photos: [photo],
      activeId: photo.id,
      origin: null,
      onClose: () => {},
      onChange: () => {},
      onToggleFavorite: vi.fn(),
      albums: [],
      onAddToAlbum: () => {},
    };
    const { rerender } = render(<PhotoViewer {...props} />);
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
    const onDelete = vi.fn();
    const onEditDate = vi.fn();
    rerender(<PhotoViewer {...props} onDelete={onDelete} onEditDate={onEditDate} />);
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    fireEvent.click(screen.getByRole('button', { name: 'Change date' }));
    expect(onDelete).toHaveBeenCalledWith(photo);
    expect(onEditDate).toHaveBeenCalledWith(photo);
  });

  it('leaves keys typed in a dialog to the dialog, not the viewer under it', () => {
    const photo = testPhoto();
    const onToggleFavorite = vi.fn();
    render(
      <>
        <PhotoViewer
          photos={[photo]}
          activeId={photo.id}
          origin={null}
          onClose={() => {}}
          onChange={() => {}}
          onToggleFavorite={onToggleFavorite}
          albums={[]}
          onAddToAlbum={() => {}}
        />
        <DateDialog takenAt="2024-05-04T18:30" busy={false} onSave={() => {}} onCancel={() => {}} />
      </>,
    );
    fireEvent.keyDown(screen.getByLabelText('Date and time'), { key: 'f' });
    expect(onToggleFavorite).not.toHaveBeenCalled();
  });

  it('puts delete in the selection toolbar for an admin only', () => {
    const base = {
      count: 2,
      allFavorited: false,
      albums: [],
      onClear: () => {},
      onFavorite: () => {},
      onAddToAlbum: () => {},
      onCreateAlbum: () => {},
    };
    const { rerender } = render(<SelectionToolbar {...base} />);
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
    const onDelete = vi.fn();
    rerender(<SelectionToolbar {...base} onDelete={onDelete} />);
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect(onDelete).toHaveBeenCalled();
  });

  it('shows deleted items as one tile that opens', () => {
    const onOpen = vi.fn();
    const item = {
      photo: testPhoto({ id: 'p1' }),
      fromPath: 'phone/a.jpg',
      trashedAt: '2025-12-02T00:00:00Z',
      daysLeft: 30,
    };
    render(
      <TrashCard
        items={[item, { ...item, photo: testPhoto({ id: 'p2' }) }]}
        loading={false}
        onOpen={onOpen}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Open deleted items, 2 items' }));
    expect(onOpen).toHaveBeenCalled();
  });

  it('restores a selection, and asks twice before deleting one for good', async () => {
    const items = ['p1', 'p2', 'p3'].map((id, i) => ({
      photo: testPhoto({ id }),
      fromPath: `phone/${id}.jpg`,
      trashedAt: '2025-12-02T00:00:00Z',
      daysLeft: 30 - i,
    }));
    const done = { done: 1, failed: [] };
    const onRestore = vi.fn().mockResolvedValue(done);
    const onPurge = vi.fn().mockResolvedValue(done);
    render(
      <TrashPage
        items={items}
        loading={false}
        loadError={false}
        onBack={() => {}}
        onRestore={onRestore}
        onPurge={onPurge}
      />,
    );
    expect(screen.getByText(/The oldest goes in 28 days/)).toBeTruthy();
    const boxes = () => screen.getAllByRole('checkbox');
    fireEvent.click(boxes()[0]);
    fireEvent.click(boxes()[2]);
    fireEvent.click(screen.getByRole('button', { name: 'Restore' }));
    expect(onRestore).toHaveBeenCalledWith(expect.objectContaining({ ids: ['p1', 'p3'] }));
    await waitFor(() => expect(screen.queryByRole('toolbar')).toBeNull());

    fireEvent.click(screen.getByRole('button', { name: 'Select all' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete now' }));
    expect(onPurge).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Delete for good' }));
    expect(onPurge).toHaveBeenCalledWith(expect.objectContaining({ ids: ['p1', 'p2', 'p3'] }));
  });
});
