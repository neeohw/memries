import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { IndexingScreen } from './IndexingScreen';

function splash(): HTMLElement {
  return screen.getByRole('status');
}

describe('IndexingScreen', () => {
  // It says one thing. A run is started, reported and stopped on the Folders
  // page, and a reader waiting for their photos has no use for a line about a
  // scan they did not ask for (ADR 0004).
  it('names what it is waiting for and nothing else', () => {
    render(<IndexingScreen leaving={false} onExited={() => {}} />);
    expect(screen.getByRole('heading', { name: 'Opening your library…' })).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.queryByRole('progressbar')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('stops eating clicks as soon as it starts fading', () => {
    // It stays mounted for 420ms after the fade, as a full-screen z-40
    // overlay. Without this, a click in that window is swallowed by something
    // the reader cannot see — which is exactly how it failed under load.
    render(<IndexingScreen leaving onExited={() => {}} />);
    expect(splash()).toHaveClass('pointer-events-none');
    expect(splash()).toHaveClass('opacity-0');
  });

  it('keeps accepting clicks while it is still the whole screen', () => {
    render(<IndexingScreen leaving={false} onExited={() => {}} />);
    expect(splash()).not.toHaveClass('pointer-events-none');
    expect(splash()).toHaveAttribute('aria-busy', 'true');
  });

  it('waits for the fade before exiting, rather than exiting at once', () => {
    const onExited = vi.fn();
    render(<IndexingScreen leaving onExited={onExited} />);
    // The gap between this and the unmount is the window the class above
    // exists to cover.
    expect(onExited).not.toHaveBeenCalled();
    expect(splash()).toHaveClass('opacity-0');
  });
});
