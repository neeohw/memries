import type { SVGProps } from 'react';

/**
 * The Memries mark: a flash above a lens, and the lens is also an eye.
 *
 * Everything in it reads two ways, and that is the whole idea.
 *
 * **The lens is a lens and an eye.** A ring with a dark pupil inside it and a
 * highlight on the glass is both the front of a camera and something looking
 * back. A photo library is the second one pretending to be the first.
 *
 * **The disc above is a flash and a sun.** It is the warm note in the mark and
 * the only painted thing, so the eye goes to it first.
 *
 * **The highlight is the flash reflected in the glass**, which is why it is
 * there and why it sits upper-left rather than centred: a reflection lands off
 * to one side. It is a hole in the pupil rather than a white dot, because
 * white only contrasts in one theme — in dark mode the pupil is near-white
 * itself. A hole shows whatever is behind the mark, so it is light on dark in
 * one theme and dark on light in the other, and visible in both.
 *
 * **There is no frame.** An earlier mark had one, and it cost 2.5 of stroke
 * plus its clearance — the subject got 23×19 of a 32×32 box, which at 16px in
 * a tab left the whole thing illegible. Frameless, the subject gets 29 of 32
 * vertically, and the lens alone is 20 wide where the framed sun was 16.
 *
 * Geometry, in a 32×32 box with 1.5 of margin top and bottom:
 *
 * - flash: centre 16,5 r 3.5
 * - lens: centre 16,20.5 ring r 8.2 stroke 3.6, so outer 10 and inner 6.4
 * - pupil: concentric, r 3.8
 * - highlight: r 1.2, its centre 1.8 up and left of the pupil's on the diagonal
 *
 * The gaps are what keep it from closing into a blob: 2 between the flash and
 * the lens, 2.6 between the ring's inner edge and the pupil, 0.8 between the
 * highlight and the pupil's edge. At 16px those are 1, 1.3 and 0.4 pixels —
 * the first two hold, and the highlight softens into a lightening of the
 * upper-left of the pupil, which is what a highlight looks like anyway.
 *
 * The composition is tall, 29 by 20 in a square box, so there is empty space
 * at the sides. That is deliberate: a square `viewBox` means every call site
 * can ask for `h-9 w-9` and get the mark undistorted, and the one place that
 * wants it tight is the favicon, which has its own copy.
 *
 * Nothing here needs an id, a gradient or a clip path. An earlier version
 * clipped to the frame and had to generate a unique id per instance, because
 * the shell renders the mark twice and hides one with CSS — two identical
 * definitions in one document, where `url(#…)` takes the first, which could be
 * the one inside a `display: none` subtree. Deleting the frame deleted that
 * whole class of bug.
 */
export function MemriesLogo({ title, ...props }: SVGProps<SVGSVGElement> & { title?: string }) {
  return (
    <svg
      viewBox="0 0 32 32"
      fill="none"
      role={title ? 'img' : undefined}
      aria-hidden={title ? undefined : true}
      {...props}
    >
      {title && <title>{title}</title>}

      <circle cx="16" cy="5" r="3.5" className="fill-peach" />
      <circle cx="16" cy="20.5" r="8.2" stroke="currentColor" strokeWidth="3.6" />

      {/* The pupil with the highlight taken out of it. Two circles as arcs,
          because `evenodd` subtracts the second from the first and only a
          single path can do that:
            pupil     centre 16,20.5    r 3.8
            highlight centre 14.73,19.23 r 1.2 */}
      <path
        d="M12.2 20.5a3.8 3.8 0 1 0 7.6 0a3.8 3.8 0 1 0-7.6 0ZM13.53 19.23a1.2 1.2 0 1 0 2.4 0a1.2 1.2 0 1 0-2.4 0Z"
        fill="currentColor"
        fillRule="evenodd"
      />
    </svg>
  );
}

/**
 * The mark beside the name, for the one place a product says what it is.
 *
 * The name is text, not paths: it is the same typeface the rest of the
 * interface uses, so it stays legible at any size, scales with a reader's font
 * settings, and is selectable and searchable. A logo you cannot copy out of
 * the page is a small rudeness.
 */
export function MemriesWordmark({ className }: { className?: string }) {
  return (
    <span className={`inline-flex items-center gap-2.5 text-plum ${className ?? ''}`}>
      <MemriesLogo className="h-7 w-7 shrink-0" />
      <span className="font-display text-xl font-semibold tracking-tight">Memries</span>
    </span>
  );
}
