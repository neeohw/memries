import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { testPhoto } from '../test/fixtures';
import { Timeline, currentGroupIndex } from './Timeline';

describe('Timeline', () => {
  it('pins the first Timeline Group as the current period', () => {
    render(
      <Timeline
        photos={[testPhoto({ takenAt: '2024-12-12T10:00:00' })]}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
      />,
    );
    expect(screen.getByLabelText('Current period')).toHaveTextContent('December 2024');
  });

  it('uses a page heading and names the granularity group', () => {
    render(
      <Timeline photos={[]} granularity="month" onGranularityChange={() => {}} onOpen={() => {}} />,
    );
    expect(screen.getByRole('heading', { level: 1, name: 'Your memries' })).toBeTruthy();
    expect(screen.getByRole('group', { name: 'Timeline zoom' })).toBeTruthy();
    expect(screen.getByRole('status')).toHaveTextContent('No memories here yet.');
    // Both directions are open from month, the middle of the ladder.
    expect(screen.getByRole('button', { name: /^Zoom out/ })).not.toBeDisabled();
    expect(screen.getByRole('button', { name: /^Zoom in/ })).not.toBeDisabled();
  });

  it('steps one zoom level per button press, and stops at the ends', () => {
    const onGranularityChange = vi.fn();
    const { rerender } = render(
      <Timeline
        photos={[testPhoto({ takenAt: '2024-12-12T10:00:00' })]}
        granularity="month"
        onGranularityChange={onGranularityChange}
        onOpen={() => {}}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /^Zoom in/ }));
    // The anchor travels with the level: App scopes the feed to the year the
    // reader was looking at (ADR 0031).
    expect(onGranularityChange).toHaveBeenCalledWith('week', '2024-12-12T10:00:00');

    rerender(
      <Timeline
        photos={[testPhoto({ takenAt: '2024-12-12T10:00:00' })]}
        granularity="week"
        onGranularityChange={onGranularityChange}
        onOpen={() => {}}
      />,
    );
    // Nothing is closer than a week, so the control says so rather than
    // silently doing nothing on a press.
    expect(screen.getByRole('button', { name: /^Zoom in/ })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: /^Zoom out/ }));
    expect(onGranularityChange).toHaveBeenLastCalledWith('month', '2024-12-12T10:00:00');
  });

  it('zooms on Ctrl + wheel and leaves a plain wheel to scroll', () => {
    const onGranularityChange = vi.fn();
    render(
      <Timeline
        photos={[testPhoto({ takenAt: '2024-12-12T10:00:00' })]}
        granularity="month"
        onGranularityChange={onGranularityChange}
        onOpen={() => {}}
      />,
    );
    const root = screen.getByRole('heading', { level: 1, name: 'Your memries' })
      .parentElement as HTMLElement;

    fireEvent.wheel(root, { deltaY: -120, deltaMode: 0 });
    expect(onGranularityChange).not.toHaveBeenCalled();

    fireEvent.wheel(root, { deltaY: -120, deltaMode: 0, ctrlKey: true });
    expect(onGranularityChange).toHaveBeenCalledWith('week', '2024-12-12T10:00:00');

    // A trackpad pinch arrives as a stream of small ctrl+wheel deltas, which
    // must add up to one level rather than counting one level each.
    onGranularityChange.mockClear();
    for (let i = 0; i < 5; i += 1) {
      fireEvent.wheel(root, { deltaY: -9, deltaMode: 0, ctrlKey: true });
    }
    expect(onGranularityChange).not.toHaveBeenCalled();
    fireEvent.wheel(root, { deltaY: -9, deltaMode: 0, ctrlKey: true });
    expect(onGranularityChange).toHaveBeenCalledTimes(1);
  });
});

describe('Timeline period header on a zoom change', () => {
  const photos = [
    testPhoto({ id: 'a', takenAt: '2026-04-09T19:48:18' }),
    testPhoto({ id: 'b', takenAt: '2023-03-02T10:00:00' }),
  ];

  function renderAt(granularity: 'year' | 'month' | 'week') {
    return render(
      <Timeline
        photos={photos}
        granularity={granularity}
        onGranularityChange={() => {}}
        onOpen={() => {}}
      />,
    );
  }

  // The header swaps labels with a slide, which reads well while scrolling.
  // A zoom change is not a scroll, and the header was remounted holding the
  // old label and handed the new one a layout effect later — so the slide
  // played "April 2026" against "2026", both on screen at once.
  it('names the new period without sliding the old one out', () => {
    const { container, rerender } = renderAt('month');
    expect(screen.getByLabelText('Current period')).toHaveTextContent('April 2026');

    rerender(
      <Timeline
        photos={photos}
        granularity="year"
        onGranularityChange={() => {}}
        onOpen={() => {}}
      />,
    );

    expect(screen.getByLabelText('Current period')).toHaveTextContent('2026');
    // One layer: the outgoing label is what put two periods on screen.
    expect(container.querySelectorAll('.period-layer').length).toBe(1);
    expect(container.querySelector('[class*="period-out-"]')).toBeNull();
  });

  it('holds to one label in both zoom directions', () => {
    const { container, rerender } = renderAt('year');
    for (const granularity of ['month', 'week', 'month', 'year'] as const) {
      rerender(
        <Timeline
          photos={photos}
          granularity={granularity}
          onGranularityChange={() => {}}
          onOpen={() => {}}
        />,
      );
      expect(container.querySelectorAll('.period-layer').length).toBe(1);
    }
  });
});

describe('Timeline date scrubber', () => {
  const HISTOGRAM = [
    { key: '2026-03', count: 20 },
    { key: '2026-02', count: 20 },
    { key: '2026-01', count: 20 },
    { key: '2025-06', count: 20 },
  ];

  const loaded = [
    testPhoto({ id: 'mar', takenAt: '2026-03-10T10:00:00' }),
    testPhoto({ id: 'feb', takenAt: '2026-02-10T10:00:00' }),
  ];

  it('offers no scrubber until the library spans more than one month', () => {
    render(
      <Timeline
        photos={loaded}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
        histogram={[{ key: '2026-03', count: 20 }]}
      />,
    );
    expect(screen.queryByRole('slider', { name: 'Jump to date' })).toBeNull();
  });

  // The track comes from the server histogram, not from what is loaded, so it
  // reaches months the timeline has not paged to yet.
  it('spans the whole library even though only two months are loaded', () => {
    render(
      <Timeline
        photos={loaded}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
        histogram={HISTOGRAM}
      />,
    );
    const slider = screen.getByRole('slider', { name: 'Jump to date' });
    expect(slider.getAttribute('aria-valuemax')).toBe('3');
    expect(screen.getByText('2025')).toBeTruthy();
  });

  it('asks for another page when the target month is not loaded', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage
        fetchNextPage={fetchNextPage}
      />,
    );
    // June 2025 is older than anything loaded, so the jump has to page back.
    fireEvent.keyDown(screen.getByRole('slider'), { key: 'End' });
    await waitFor(() => {
      expect(fetchNextPage).toHaveBeenCalled();
    });
    expect(screen.getByRole('slider').getAttribute('aria-busy')).toBe('true');
  });

  it('does not page when the target month is already loaded', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage
        fetchNextPage={fetchNextPage}
      />,
    );
    expect(screen.getByRole('slider').getAttribute('aria-valuenow')).toBe('0');

    // February is loaded, so this resolves without a request.
    fireEvent.keyDown(screen.getByRole('slider'), { key: 'ArrowDown' });
    await waitFor(() => {
      // The thumb followed the list to February, which is how we know the jump
      // actually resolved rather than quietly doing nothing.
      expect(screen.getByRole('slider').getAttribute('aria-valuenow')).toBe('1');
    });
    expect(screen.getByRole('slider').getAttribute('aria-busy')).toBeNull();
    expect(fetchNextPage).not.toHaveBeenCalled();
  });

  // Otherwise a jump past the end of an exhausted library would hang on "…".
  it('settles on the oldest loaded month when there are no more pages', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="month"
        onGranularityChange={() => {}}
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage={false}
        fetchNextPage={fetchNextPage}
      />,
    );
    fireEvent.keyDown(screen.getByRole('slider'), { key: 'End' });
    await waitFor(() => {
      // June 2025 is unreachable, so it lands on February, the oldest loaded
      // month, instead of waiting forever for a page that is not coming.
      expect(screen.getByRole('slider').getAttribute('aria-valuenow')).toBe('1');
    });
    expect(screen.getByRole('slider').getAttribute('aria-busy')).toBeNull();
    expect(fetchNextPage).not.toHaveBeenCalled();
  });
});

/**
 * Drilling out of year view starts the scoped feed at the top of the clicked
 * year, so the photo to land on may be several pages into it (ADR 0031). The
 * anchor arrives as a prop because the query key change unmounts the
 * timeline, so a ref cannot carry it across.
 */
describe('Timeline landing on an anchor it was mounted with', () => {
  const HISTOGRAM = [
    { key: '2019-12', count: 20 },
    { key: '2019-11', count: 20 },
    { key: '2019-07', count: 20 },
  ];

  const loaded = [
    testPhoto({ id: 'dec', takenAt: '2019-12-20T10:00:00' }),
    testPhoto({ id: 'nov', takenAt: '2019-11-04T10:00:00' }),
  ];

  it('scrolls to the anchor without a request when it is already loaded', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="week"
        onGranularityChange={() => {}}
        anchorTakenAt="2019-11-04T10:00:00"
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage
        fetchNextPage={fetchNextPage}
      />,
    );
    await waitFor(() => {
      // The thumb followed the list off the newest group, which is how we know
      // the anchor was sought rather than quietly dropped.
      expect(screen.getByRole('slider').getAttribute('aria-valuenow')).toBe('1');
    });
    expect(fetchNextPage).not.toHaveBeenCalled();
  });

  it('pages down until the feed reaches the anchor', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="week"
        onGranularityChange={() => {}}
        anchorTakenAt="2019-07-14T18:30:01"
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage
        fetchNextPage={fetchNextPage}
      />,
    );
    await waitFor(() => {
      expect(fetchNextPage).toHaveBeenCalled();
    });
  });

  // Otherwise a photo the window's UTC edge left out would page the whole
  // library and then hang on "…".
  it('settles on the oldest loaded group when no more pages are coming', async () => {
    const fetchNextPage = vi.fn();
    render(
      <Timeline
        photos={loaded}
        granularity="week"
        onGranularityChange={() => {}}
        anchorTakenAt="2019-07-14T18:30:01"
        onOpen={() => {}}
        histogram={HISTOGRAM}
        hasNextPage={false}
        fetchNextPage={fetchNextPage}
      />,
    );
    await waitFor(() => {
      expect(screen.getByRole('slider').getAttribute('aria-valuenow')).toBe('1');
    });
    expect(screen.getByRole('slider').getAttribute('aria-busy')).toBeNull();
    expect(fetchNextPage).not.toHaveBeenCalled();
  });
});

describe('currentGroupIndex', () => {
  const handle = (endIndex: number) => ({ findEndIndex: () => endIndex });
  // The browser's three numbers, which is what the function reads now: virtua's
  // own scrollSize is measured rows plus an estimate for the rest, and the
  // estimate does not have to converge.
  const port = (over: { scrollHeight: number; clientHeight: number; scrollTop: number }) => over;

  it('names the group at the top of the viewport while there is room to scroll', () => {
    expect(
      currentGroupIndex(
        handle(7),
        3,
        port({ scrollHeight: 4000, clientHeight: 800, scrollTop: 1200 }),
        9,
      ),
    ).toBe(3);
  });

  it('names the last group on screen once the list is scrolled to its end', () => {
    // The final group has nothing below it, so the scroll clamps with an older
    // group still under the top edge and findStartIndex keeps naming it.
    expect(
      currentGroupIndex(
        handle(9),
        7,
        port({ scrollHeight: 4000, clientHeight: 800, scrollTop: 3200 }),
        9,
      ),
    ).toBe(9);
  });

  it('tolerates a fractional pixel short of the exact end', () => {
    expect(
      currentGroupIndex(
        handle(9),
        7,
        port({ scrollHeight: 4000, clientHeight: 800, scrollTop: 3198.4 }),
        9,
      ),
    ).toBe(9);
  });

  it('keeps the start group when the end index is not past it', () => {
    expect(
      currentGroupIndex(
        handle(0),
        2,
        port({ scrollHeight: 800, clientHeight: 800, scrollTop: 0 }),
        9,
      ),
    ).toBe(2);
  });

  // The regression this signature exists for: the reader is at the end by the
  // browser's reckoning, and nothing else gets a say.
  it('names the last group even where virtua would still think there is room', () => {
    expect(
      currentGroupIndex(
        handle(6),
        5,
        port({ scrollHeight: 2272, clientHeight: 547, scrollTop: 1725 }),
        6,
      ),
    ).toBe(6);
  });

  // The list renders the load-more marker after the groups, so at the end of
  // the list findEndIndex names an item that is not a group at all. Unclamped,
  // the caller read groups[end] as undefined and left the stale label up.
  it('never names an index past the last group', () => {
    expect(
      currentGroupIndex(
        handle(7),
        5,
        port({ scrollHeight: 4000, clientHeight: 800, scrollTop: 3200 }),
        6,
      ),
    ).toBe(6);
  });

  it('falls back to the start group without a scrollport to measure', () => {
    expect(currentGroupIndex(handle(9), 4, null, 9)).toBe(4);
  });

  it('falls back to the start group with no list handle', () => {
    expect(
      currentGroupIndex(
        null,
        4,
        port({ scrollHeight: 4000, clientHeight: 800, scrollTop: 3200 }),
        9,
      ),
    ).toBe(4);
  });
});
