import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { testPhoto } from '../test/fixtures';
import { ConfirmDeleteDialog, DateDialog } from './EditDialogs';
import { PhotoViewer } from './PhotoViewer';
import { SelectionToolbar } from './SelectionToolbar';
import { TrashView } from './TrashView';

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

  it('lists deleted items with the days left, restores, and asks twice before deleting for good', async () => {
    const photo = testPhoto({ id: 'p1' });
    const onRestore = vi.fn().mockResolvedValue(undefined);
    const onPurge = vi.fn().mockResolvedValue(undefined);
    render(
      <TrashView
        items={[
          {
            photo,
            fromPath: 'phone/IMG-20240504-WA0001.jpg',
            trashedAt: '2025-12-02T00:00:00Z',
            daysLeft: 30,
          },
        ]}
        loading={false}
        loadError={false}
        onRestore={onRestore}
        onPurge={onPurge}
      />,
    );
    expect(screen.getByText('phone/IMG-20240504-WA0001.jpg')).toBeTruthy();
    expect(screen.getByText(/Removed in 30 days/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Restore' }));
    expect(onRestore).toHaveBeenCalledWith('p1');
    await screen.findByRole('button', { name: 'Delete now' });
    fireEvent.click(screen.getByRole('button', { name: 'Delete now' }));
    expect(onPurge).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Delete for good' }));
    expect(onPurge).toHaveBeenCalledWith('p1');
  });
});
