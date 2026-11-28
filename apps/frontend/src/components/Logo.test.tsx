import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { MemriesLogo, MemriesWordmark } from './Logo';

describe('MemriesLogo', () => {
  // It is decoration beside a name most of the time, and the one thing that
  // says what the product is the rest of the time. Those want different
  // answers from a screen reader.
  it('is hidden from a screen reader unless it is given a name', () => {
    const { container, rerender } = render(<MemriesLogo />);
    expect(container.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');

    rerender(<MemriesLogo title="Memries" />);
    expect(screen.getByRole('img', { name: 'Memries' })).toBeTruthy();
  });

  it('inherits the colour it sits in, so one mark serves both themes', () => {
    const { container } = render(<MemriesLogo />);
    const painted = [...container.querySelectorAll('[fill], [stroke]')].map(
      (node) => node.getAttribute('fill') ?? node.getAttribute('stroke'),
    );
    // Only the flash is painted; everything else follows the text colour.
    expect(painted.filter((value) => value === 'currentColor').length).toBeGreaterThan(0);
    expect(container.querySelector('.fill-peach')).toBeTruthy();
  });

  // The flash sits above the lens on one axis. Nudge either off it and the
  // mark stops being a camera and becomes two unrelated circles.
  it('stacks the flash above the lens on the same axis', () => {
    const { container } = render(<MemriesLogo />);
    const circles = [...container.querySelectorAll('circle')];
    expect(circles.map((circle) => circle.getAttribute('cx'))).toEqual(['16', '16']);
    const [flash, lens] = circles.map((circle) => Number(circle.getAttribute('cy')));
    expect(flash).toBeLessThan(lens);
  });

  // The highlight is the flash reflected in the glass, and it is subtracted
  // from the pupil rather than painted over it. A painted one would need a
  // colour: white disappears into a near-white pupil in dark mode, and the
  // mark has no background of its own to borrow. A hole shows whatever is
  // behind the mark, so it contrasts in both themes.
  it('cuts the highlight out of the pupil instead of painting it', () => {
    const { container } = render(<MemriesLogo />);
    const pupil = container.querySelector('path');
    expect(pupil).toHaveAttribute('fill-rule', 'evenodd');
    // Two subpaths: the pupil, then the highlight taken out of it.
    expect(pupil?.getAttribute('d')?.match(/M/g)).toHaveLength(2);
  });

  // The shell renders the mark twice and hides one with CSS, so both are in
  // the document. An earlier version clipped to a frame and needed a
  // generated id per instance, because url(#…) takes the first match and that
  // could be the definition inside the display:none subtree — which paints
  // nothing. No ids, no such bug.
  it('needs no ids, so any number of copies can share a document', () => {
    const { container } = render(
      <>
        <MemriesLogo />
        <MemriesLogo />
      </>,
    );
    expect(container.querySelectorAll('[id]')).toHaveLength(0);
    expect(container.querySelectorAll('defs, clipPath, mask')).toHaveLength(0);
  });
});

describe('MemriesWordmark', () => {
  // Text, not paths: it stays legible at any size, follows a reader's font
  // settings, and can be copied out of the page.
  it('spells the name as selectable text', () => {
    render(<MemriesWordmark />);
    expect(screen.getByText('Memries')).toBeTruthy();
  });
});
