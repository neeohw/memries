import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion';
import { formatCompactDate, formatDayLabel, formatTime } from '../lib/formatDate';
import { photoViewerAlt } from '../lib/photoName';
import { VideoStage } from './VideoStage';
import { photoLocation } from '../lib/photoLocation';
import { viewerFallbackSrc } from '../lib/photoSrc';
import { resolveViewerGesture } from '../lib/viewerGesture';
import {
  clampZoom,
  distance,
  DOUBLE_TAP_MS,
  DOUBLE_TAP_PX,
  doubleTapZoom,
  isZoomed,
  midpoint,
  pinchZoom,
  ZOOM_REST,
  type Point,
  type ViewerZoom,
} from '../lib/viewerZoom';
import {
  rotatedFit,
  screenTurnsPhotos,
  shouldRotatePhoto,
  viewerImageBox,
} from '../lib/viewerRotation';
import type { Album, Photo } from '../models/photo';
import {
  AlbumIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CloseIcon,
  HeartIcon,
  NewTabIcon,
  TodayIcon,
  TrashIcon,
} from './icons';
import { PhotoActionsMenu } from './PhotoActionsMenu';

type ViewerMotion = 'opening' | 'open' | 'navigating' | 'closing' | 'reduced';

export function PhotoViewer({
  photos,
  activeId,
  origin,
  onClose,
  onChange,
  onToggleFavorite,
  albums,
  onAddToAlbum,
  showPosition = false,
  onEditDate,
  onDelete,
}: {
  photos: Photo[];
  activeId: string;
  origin: DOMRect | null;
  onClose: () => void;
  onChange: (id: string) => void;
  onToggleFavorite: (id: string, favorite: boolean) => void;
  albums: Album[];
  onAddToAlbum: (albumId: string, photoId: string) => void;
  /**
   * Whether "3 of 11" is worth a line under the photo.
   *
   * In an Album it is: the set is finite, someone chose what is in it, and the
   * order is part of what they made. In the library or in Favorites it is
   * noise dressed as information — the set is the whole timeline, which pages
   * as the reader moves, so the total is whatever has loaded so far rather
   * than how many photos there are, and the position counts from a start the
   * reader never picked. The line is dropped there, and with it the one row of
   * chrome between the photo and the bottom of the screen.
   */
  showPosition?: boolean;
  /** An admin's: correct the date in the file (ADR 0035). Absent for a reader. */
  onEditDate?: (photo: Photo) => void;
  /** An admin's: move the file to the deleted items (ADR 0035). */
  onDelete?: (photo: Photo) => void;
}) {
  const reducedMotion = usePrefersReducedMotion();
  const { t, intl } = useI18n();
  const index = Math.max(
    0,
    photos.findIndex((photo) => photo.id === activeId),
  );
  const photo = photos[index];
  const dialogRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const imgRef = useRef<HTMLImageElement>(null);
  const originRef = useRef(origin);
  const startRef = useRef<{ x: number; y: number } | null>(null);
  const dragRef = useRef({ x: 0, y: 0 });
  const closingRef = useRef(false);
  const [drag, setDrag] = useState({ x: 0, y: 0 });
  /**
   * Pinch-to-zoom (lib/viewerZoom). Every finger on the stage is tracked by
   * pointer id: one finger swipes at rest and pans when zoomed, two pinch.
   * `gestureRef` holds what the fingers are doing until the last one lifts,
   * so a pinch that ends with one finger still down does not turn into a
   * swipe to the next photo.
   */
  const [zoom, setZoom] = useState<ViewerZoom>(ZOOM_REST);
  const [zoomGlide, setZoomGlide] = useState(false);
  const pointersRef = useRef(new Map<number, Point>());
  const gestureRef = useRef<'swipe' | 'pinch' | 'pan' | 'spent' | null>(null);
  const pinchRef = useRef<{ zoom: ViewerZoom; mid: Point; distance: number } | null>(null);
  const panRef = useRef<{ zoom: ViewerZoom; at: Point } | null>(null);
  const tapRef = useRef<{ time: number; at: Point; moved: boolean } | null>(null);
  const lastTapRef = useRef<{ time: number; at: Point } | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const [stageBox, setStageBox] = useState({ w: 0, h: 0 });
  /**
   * Whether this device turns a photo the screen is the wrong shape for.
   *
   * Measured once: a laptop does not become a phone while the viewer is open,
   * and the answer is wanted for the photo, both its neighbours and the open
   * animation on every render.
   */
  const screenTurns = useMemo(() => screenTurnsPhotos(), []);
  /**
   * An animation in flight after the finger lifts: `to` is where the layer is
   * heading, `commit` the step to take once it arrives, 0 for a snap back.
   * Mirrored in a ref because the timeout that backstops `transitionend` reads
   * it from outside React's view.
   */
  const [glide, setGlide] = useState<{ to: number; commit: -1 | 0 | 1 } | null>(null);
  const glideRef = useRef<{ to: number; commit: -1 | 0 | 1 } | null>(null);
  const glideTimer = useRef(0);
  const favoriteLabel = photo?.favorite
    ? t('selection.removeFromFavorites')
    : t('selection.addToFavorites');
  /**
   * Two sources per photo, shown in order.
   *
   * `/api/original` reads the file from its Source, which on a self-hosted box
   * is a NAS at the end of a wifi link. `/api/thumb` reads the 1024 JPEG the
   * indexer already wrote to the local cache and serves it `immutable`. So the
   * thumb goes up straight away and the original replaces it once it has
   * decoded — at 1024 on a phone the swap is hard to catch, and what it buys
   * is a round trip over the wire off the critical path of every open and
   * every swipe. Before this the stage stayed empty until the NAS answered.
   */
  const original = photo?.imageUrl ?? '';
  const preview = photo ? viewerFallbackSrc(photo) : '';
  const imageIdentity = `${photo?.id ?? ''}:${original}`;
  const [src, setSrc] = useState(preview);
  const [seenImageIdentity, setSeenImageIdentity] = useState(imageIdentity);
  const [albumPickerOpen, setAlbumPickerOpen] = useState(false);
  const [motion, setMotion] = useState<ViewerMotion>(reducedMotion ? 'reduced' : 'opening');
  const [motionPhotoId, setMotionPhotoId] = useState(photo?.id);

  if (seenImageIdentity !== imageIdentity) {
    setSeenImageIdentity(imageIdentity);
    setSrc(preview);
    setAlbumPickerOpen(false);
  }

  // Decoded off-screen, so the swap is a paint rather than a gap.
  useEffect(() => {
    if (!original || original === preview) return;
    let live = true;
    const loader = new Image();
    loader.onload = () => {
      if (live) setSrc(original);
    };
    loader.src = original;
    return () => {
      live = false;
      loader.onload = null;
    };
  }, [original, preview]);

  if (photo?.id !== motionPhotoId) {
    setMotionPhotoId(photo?.id);
    // Each photo opens fitted, whatever the last one was zoomed to.
    setZoom(ZOOM_REST);
    setZoomGlide(false);
    if (!reducedMotion) setMotion('navigating');
  }

  useEffect(() => {
    if (motion !== 'navigating') return;
    const timer = window.setTimeout(() => {
      setMotion((current) => (current === 'navigating' ? 'open' : current));
    }, 280);
    return () => window.clearTimeout(timer);
  }, [motion, photo?.id]);

  useEffect(() => {
    closeRef.current?.focus();
    const previous = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = previous;
    };
  }, []);

  const close = () => {
    if (closingRef.current) return;
    closingRef.current = true;
    if (albumPickerOpen) setAlbumPickerOpen(false);
    if (reducedMotion) {
      onClose();
      return;
    }
    setMotion('closing');
    const img = imgRef.current;
    const card = originRef.current;
    if (img && card) {
      const dest = img.getBoundingClientRect();
      if (dest.width > 0 && dest.height > 0) {
        const scaleX = card.width / dest.width;
        const scaleY = card.height / dest.height;
        const dx = card.left + card.width / 2 - (dest.left + dest.width / 2);
        const dy = card.top + card.height / 2 - (dest.top + dest.height / 2);
        img.style.transition = 'transform 280ms ease, opacity 240ms ease';
        img.style.transform = `translate(${dx}px, ${dy}px) scale(${scaleX}, ${scaleY})`;
        img.style.opacity = '0.45';
      }
    }
    window.setTimeout(onClose, 280);
  };

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      // A dialog over the viewer owns its keys: arrows move the cursor in a
      // date field there, and F is a letter (ADR 0035).
      if (event.target instanceof Element && event.target.closest('[data-edit-dialog]')) return;
      if (event.key === 'Escape') {
        if (albumPickerOpen) setAlbumPickerOpen(false);
        else close();
      }
      if (event.key === 'ArrowLeft' && index > 0) onChange(photos[index - 1].id);
      if (event.key === 'ArrowRight' && index < photos.length - 1) onChange(photos[index + 1].id);
      if ((event.key === 'f' || event.key === 'F') && photo)
        onToggleFavorite(photo.id, !photo.favorite);
      if (event.key === 'Tab' && dialogRef.current && !albumPickerOpen) {
        const focusable = [
          ...dialogRef.current.querySelectorAll<HTMLElement>('button:not([disabled])'),
        ];
        if (focusable.length === 0) return;
        const first = focusable[0];
        const last = focusable[lastIndex(focusable)];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first.focus();
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  /**
   * The stage's own box, for sizing a turned photo.
   *
   * Measured rather than derived: the stage is what is left after the header,
   * the padding and the arrows, and that changes with the viewport, the
   * orientation and which layout the header is in.
   */
  useLayoutEffect(() => {
    const node = stageRef.current;
    if (!node) return;
    const read = () => {
      const box = node.getBoundingClientRect();
      setStageBox({ w: Math.round(box.width), h: Math.round(box.height) });
    };
    read();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(read);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const img = imgRef.current;
    const card = originRef.current;
    // The open morph flies the card's rectangle to the image's, in screen
    // coordinates. A turned image is in a rotated frame, where that
    // translation points somewhere else entirely, so the morph is skipped and
    // the photo simply appears. Decided from the viewport rather than from
    // `stageBox`, which is a state value this effect would race.
    const willRotate = shouldRotatePhoto(
      photos[index],
      { w: window.innerWidth, h: window.innerHeight },
      screenTurns,
    );
    if (!img || !card || reducedMotion || willRotate) {
      setMotion(reducedMotion ? 'reduced' : 'open');
      return;
    }
    const dest = img.getBoundingClientRect();
    if (dest.width === 0 || dest.height === 0) {
      setMotion('open');
      return;
    }
    const scaleX = card.width / dest.width;
    const scaleY = card.height / dest.height;
    const dx = card.left + card.width / 2 - (dest.left + dest.width / 2);
    const dy = card.top + card.height / 2 - (dest.top + dest.height / 2);
    img.style.transform = `translate(${dx}px, ${dy}px) scale(${scaleX}, ${scaleY})`;
    img.style.transition = 'none';
    const frame = requestAnimationFrame(() => {
      img.style.transition = 'transform 280ms ease';
      img.style.transform = 'none';
    });
    const done = window.setTimeout(() => setMotion('open'), 280);
    return () => {
      cancelAnimationFrame(frame);
      window.clearTimeout(done);
    };
    // Open FLIP runs once from the card that launched the viewer.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!photo) return null;

  const go = (delta: number) => {
    const next = index + delta;
    if (next < 0 || next >= photos.length) return;
    onChange(photos[next].id);
    setDrag({ x: 0, y: 0 });
  };

  /**
   * Ends a glide: drop the animation, put the layer back at rest, and take the
   * step it was gliding towards.
   *
   * In one commit, which is what keeps it seamless. The animation finishes
   * with the neighbour centred, and after the step that neighbour *is* the
   * photo, centred at rest — so nothing moves and there is nothing to see.
   */
  const settle = () => {
    const pending = glideRef.current;
    if (!pending) return;
    glideRef.current = null;
    window.clearTimeout(glideTimer.current);
    setGlide(null);
    dragRef.current = { x: 0, y: 0 };
    setDrag({ x: 0, y: 0 });
    if (pending.commit) go(pending.commit);
  };

  const beginGlide = (to: number, commit: -1 | 0 | 1) => {
    if (reducedMotion) {
      dragRef.current = { x: 0, y: 0 };
      setDrag({ x: 0, y: 0 });
      if (commit) go(commit);
      return;
    }
    glideRef.current = { to, commit };
    setGlide({ to, commit });
    // `transitionend` never fires for a transition that changes nothing, and a
    // glide to where the layer already sits is exactly that.
    window.clearTimeout(glideTimer.current);
    glideTimer.current = window.setTimeout(settle, 320);
  };

  const canPrev = index > 0;
  const canNext = index < photos.length - 1;
  // Constant: the backdrop used to thin out as the photo was dragged down
  // towards being dismissed, and there is no dismiss to telegraph any more.
  const backdrop = 0.8;

  // Sideways only, and the whole layer moves rather than the photo alone, so
  // the neighbour travelling in beside it keeps station with the finger.
  const offset = glide ? glide.to : drag.x;
  const prevPhoto = index > 0 ? photos[index - 1] : undefined;
  const nextPhoto = index < photos.length - 1 ? photos[index + 1] : undefined;

  // A quarter turn for a photo the screen is the wrong shape for, so a
  // landscape photo on an upright phone uses the long axis of the glass. Only
  // a phone or a tablet: a laptop shows every photo the way up it was shot.
  const frame = {
    w: stageBox.w || window.innerWidth,
    h: stageBox.h || window.innerHeight,
  };
  const rotated = shouldRotatePhoto(photo, frame, screenTurns);
  // Which file this is: the indexed Folder's name and the path below it, shown
  // while a pointer rests on the picture (ADR 0013).
  const fileLocation = photoLocation(photo);
  const fit = rotated && stageBox.w && stageBox.h ? rotatedFit(stageBox) : null;
  // A turned image is laid out in its own unturned box, so it is measured
  // against the stage with the axes swapped.
  const imageStage = fit ? { w: fit.maxWidth, h: fit.maxHeight } : stageBox;
  // One box for both sources, so the thumb does not jump when the original
  // replaces it.
  const imageBox = viewerImageBox(photo, imageStage);
  // Only the turn: the drag lives on the layer above, which keeps it in screen
  // coordinates so a sideways swipe moves sideways whichever way the picture
  // is facing.
  const imageTransform = rotated ? 'rotate(90deg)' : undefined;

  // A clip has its own controls to hold a finger, and nothing to zoom into.
  const zoomable = photo.kind !== 'video';
  // The photo as drawn at rest, in screen orientation: a turned photo's box is
  // laid out unturned, so its sides swap on the way to the screen.
  const visual = imageBox
    ? rotated
      ? { width: imageBox.height, height: imageBox.width }
      : imageBox
    : { width: frame.w, height: frame.h };
  const fitZoom = (next: ViewerZoom) => clampZoom(next, visual, frame);
  const zoomed = zoomable && isZoomed(zoom);

  /** A screen point relative to the stage's centre, where the zoom's origin is. */
  const fromCentre = (point: Point): Point => {
    const box = stageRef.current?.getBoundingClientRect();
    if (!box) return { x: 0, y: 0 };
    return { x: point.x - box.left - box.width / 2, y: point.y - box.top - box.height / 2 };
  };

  /** The two fingers of a pinch, as a midpoint from the centre and a spread. */
  const fingers = () => {
    const [a, b] = [...pointersRef.current.values()];
    return { mid: fromCentre(midpoint(a, b)), distance: distance(a, b) };
  };

  /** Drop a swipe in progress, for when a second finger makes it a pinch. */
  const abandonSwipe = () => {
    startRef.current = null;
    if (dragRef.current.x || dragRef.current.y) {
      dragRef.current = { x: 0, y: 0 };
      setDrag({ x: 0, y: 0 });
    }
  };

  /** Swipe to a neighbour, or glide back, once the swiping finger lifts. */
  const endSwipe = () => {
    const { x, y } = dragRef.current;
    startRef.current = null;
    const gesture = resolveViewerGesture(x, y);
    const width = stageBox.w || Math.abs(x);
    // Only where there is something to go to: a swipe past the
    // last photo glides back rather than off the end.
    if (gesture === 'next' && canNext) beginGlide(-width, 1);
    else if (gesture === 'prev' && canPrev) beginGlide(width, -1);
    else if (x || y) beginGlide(0, 0);
  };

  /**
   * A tap that lifted without travelling. Two in quick succession at the same
   * spot zoom in on it, or back out. Touch only: a double click on a laptop
   * keeps meaning nothing here, as it always has.
   */
  const tapped = (at: Point, time: number) => {
    const last = lastTapRef.current;
    if (last && time - last.time <= DOUBLE_TAP_MS && distance(last.at, at) <= DOUBLE_TAP_PX) {
      lastTapRef.current = null;
      setZoomGlide(true);
      setZoom(fitZoom(doubleTapZoom(zoom, fromCentre(at))));
      return;
    }
    lastTapRef.current = { time, at };
  };

  /** A neighbour, drawn from the local thumb and one stage away. */
  const peek = (neighbour: Photo | undefined, side: 'prev' | 'next') => {
    if (!neighbour) return null;
    const turn = shouldRotatePhoto(neighbour, frame, screenTurns);
    const turned = turn && stageBox.w && stageBox.h ? rotatedFit(stageBox) : null;
    // The same box the photo itself gets, so a neighbour travelling in beside
    // it is the size it will be once it arrives.
    const box = viewerImageBox(
      neighbour,
      turned ? { w: turned.maxWidth, h: turned.maxHeight } : stageBox,
    );
    return (
      <div
        aria-hidden
        data-viewer-peek={side}
        className="absolute inset-0 flex items-center justify-center"
        style={{ transform: `translateX(${side === 'next' ? '100%' : '-100%'})` }}
      >
        <img
          src={viewerFallbackSrc(neighbour)}
          alt=""
          draggable={false}
          className="max-h-full max-w-full rounded-2xl object-contain shadow-lift"
          style={{
            transform: turn ? 'rotate(90deg)' : undefined,
            ...(box ? boxStyle(box) : null),
          }}
        />
      </div>
    );
  };

  return (
    <>
      <div
        ref={dialogRef}
        className={`fixed inset-0 z-50 flex flex-col overflow-x-hidden backdrop-blur-xl ${
          reducedMotion ? '' : motion === 'opening' ? 'viewer-backdrop-in' : ''
        } ${!reducedMotion && motion === 'closing' ? 'viewer-backdrop-out' : ''}`}
        style={{ backgroundColor: `rgba(0, 0, 0, ${motion === 'closing' ? 0 : backdrop})` }}
        role="dialog"
        aria-modal="true"
        aria-labelledby="viewer-title"
        aria-describedby={showPosition ? 'viewer-position' : undefined}
        aria-hidden={albumPickerOpen || undefined}
        data-viewer-motion={motion}
        data-viewer-day={formatDayLabel(photo.takenAt)}
        data-viewer-favorite={photo.favorite ? 'true' : 'false'}
        data-reduced-motion={reducedMotion ? 'true' : 'false'}
        data-origin={origin ? 'card' : 'none'}
        onClick={close}
      >
        <div
          className={`flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden px-3 py-3 min-[800px]:px-8 min-[800px]:py-6 ${
            reducedMotion ? '' : 'viewer-chrome-in'
          }`}
          onClick={(event) => event.stopPropagation()}
        >
          {/*
            Two rows on a tall viewport, one on a short one, and the date is
            the same element in both. It has to be: it carries the dialog's
            accessible name through aria-labelledby, so it cannot be rendered
            twice or hidden in one of the layouts.

            `flex-wrap` plus `order` does the moving. Tall, the date takes the
            full width and wraps onto its own line under the buttons, which is
            where it has always been. On a phone held sideways, height is the
            scarce axis and a landscape photo is the thing that wants it, so
            the date sits between the close button and the actions instead and
            that row costs nothing beyond the buttons already there.

            Keyed on height, not on `orientation`: a desktop window is
            landscape too and has the room. 500px catches a phone on its side
            (a Pixel 5 is 393 tall there) and leaves tablets alone.
          */}
          <div className="flex shrink-0 flex-wrap items-center gap-3 text-white">
            <button
              ref={closeRef}
              type="button"
              onClick={close}
              className="order-1 grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
              aria-label={t('photo.close')}
            >
              <CloseIcon className="h-5 w-5" />
            </button>

            <h2
              id="viewer-title"
              className="order-3 w-full text-center text-xs uppercase tracking-[0.16em] text-white/80 [@media(max-height:500px)]:order-2 [@media(max-height:500px)]:w-auto [@media(max-height:500px)]:flex-1"
            >
              {formatCompactDate(photo.takenAt)} · {formatTime(photo.takenAt)}
            </h2>

            <div className="order-2 ml-auto flex items-center gap-2 [@media(max-height:500px)]:order-3 [@media(max-height:500px)]:ml-0">
              {/*
                A real link, not a button that calls window.open: it honours
                cmd-click and middle-click, needs no popup-blocker exception,
                and the file is served by the same origin either way. For a
                format no browser can show, /api/original answers with the 2048
                display rendition rather than the raw bytes (ADR 0025), so what
                opens is always something that renders.
              */}
              <a
                href={photo.imageUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
                aria-label={t('photo.openOriginal')}
                title={t('photo.openOriginal')}
              >
                <NewTabIcon className="h-5 w-5" />
              </a>
              {onEditDate && (
                <button
                  type="button"
                  onClick={() => onEditDate(photo)}
                  className="grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
                  aria-label={t('edit.editDate')}
                  title={t('edit.editDate')}
                >
                  <TodayIcon className="h-5 w-5" />
                </button>
              )}
              {onDelete && (
                <button
                  type="button"
                  onClick={() => onDelete(photo)}
                  className="grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
                  aria-label={t('edit.delete')}
                  title={t('edit.delete')}
                >
                  <TrashIcon className="h-5 w-5" />
                </button>
              )}
              <button
                type="button"
                onClick={() => setAlbumPickerOpen(true)}
                className="grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
                aria-label={t('selection.addToAlbum')}
                title={t('selection.addToAlbum')}
              >
                <AlbumIcon className="h-5 w-5" />
              </button>
              <button
                type="button"
                onClick={() => onToggleFavorite(photo.id, !photo.favorite)}
                className="grid h-11 w-11 min-h-11 min-w-11 place-items-center rounded-full bg-white/10 transition duration-200 hover:bg-white/20 active:scale-95"
                // Was hardcoded English, the one label in this dialog that
                // never reached the catalogue (ADR 0021). Same words, so
                // nothing that matches on the name changes.
                aria-label={favoriteLabel}
                title={favoriteLabel}
                aria-pressed={photo.favorite}
              >
                <HeartIcon
                  className={`h-5 w-5 ${photo.favorite ? 'text-peach heart-pop' : ''}`}
                  filled={photo.favorite}
                />
              </button>
            </div>
          </div>

          <div className="flex min-h-0 min-w-0 flex-1 items-stretch gap-1 py-3 min-[640px]:gap-3">
            <button
              type="button"
              onClick={() => go(-1)}
              disabled={!canPrev}
              // `viewer-step` takes it out of sight, but not out of the
              // accessibility tree, where a touchscreen has no swipe to offer
              // a screen reader. See styles/app.css.
              className="viewer-step grid h-11 w-11 min-h-11 min-w-11 shrink-0 self-center place-items-center rounded-full bg-white/10 text-white transition duration-200 hover:bg-white/20 disabled:opacity-30"
              aria-label={t('photo.previous')}
            >
              <ChevronLeftIcon className="h-5 w-5" />
            </button>
            <div
              ref={stageRef}
              data-viewer-stage
              data-viewer-rotated={rotated || undefined}
              className="relative flex min-h-0 min-w-0 flex-1 touch-none items-center justify-center overflow-hidden"
              data-viewer-zoom={zoomed ? zoom.scale.toFixed(2) : undefined}
              onPointerDown={(event) => {
                if (closingRef.current) return;
                event.currentTarget.setPointerCapture(event.pointerId);
                const at = { x: event.clientX, y: event.clientY };
                const pointers = pointersRef.current;
                pointers.set(event.pointerId, at);
                setZoomGlide(false);
                if (pointers.size === 1) {
                  tapRef.current = { time: event.timeStamp, at, moved: false };
                  if (zoomed) {
                    gestureRef.current = 'pan';
                    panRef.current = { zoom, at };
                  } else {
                    gestureRef.current = 'swipe';
                    startRef.current = at;
                  }
                } else if (pointers.size === 2) {
                  abandonSwipe();
                  tapRef.current = null;
                  if (zoomable) {
                    gestureRef.current = 'pinch';
                    pinchRef.current = { zoom: zoomed ? zoom : ZOOM_REST, ...fingers() };
                  } else {
                    gestureRef.current = 'spent';
                  }
                }
              }}
              onPointerMove={(event) => {
                const pointers = pointersRef.current;
                if (!pointers.has(event.pointerId)) return;
                const at = { x: event.clientX, y: event.clientY };
                pointers.set(event.pointerId, at);
                const tap = tapRef.current;
                if (tap && distance(tap.at, at) > DOUBLE_TAP_PX / 3) tap.moved = true;
                const gesture = gestureRef.current;
                if (gesture === 'swipe' && startRef.current) {
                  const next = {
                    x: event.clientX - startRef.current.x,
                    y: event.clientY - startRef.current.y,
                  };
                  dragRef.current = next;
                  setDrag(next);
                } else if (gesture === 'pan' && panRef.current) {
                  const start = panRef.current;
                  setZoom(
                    fitZoom({
                      scale: start.zoom.scale,
                      x: start.zoom.x + at.x - start.at.x,
                      y: start.zoom.y + at.y - start.at.y,
                    }),
                  );
                } else if (gesture === 'pinch' && pinchRef.current && pointers.size >= 2) {
                  setZoom(fitZoom(pinchZoom(pinchRef.current.zoom, pinchRef.current, fingers())));
                }
              }}
              onPointerUp={(event) => {
                const pointers = pointersRef.current;
                if (!pointers.delete(event.pointerId)) return;
                const gesture = gestureRef.current;
                if (gesture === 'swipe') endSwipe();
                if (gesture === 'pinch' && pointers.size === 1) {
                  // The finger still down carries on as a pan if the photo
                  // stayed zoomed, and does nothing at all if it did not.
                  const [rest] = [...pointers.values()];
                  if (isZoomed(zoom)) {
                    gestureRef.current = 'pan';
                    panRef.current = { zoom, at: rest };
                  } else {
                    gestureRef.current = 'spent';
                  }
                }
                if (pointers.size > 0) return;
                gestureRef.current = null;
                const tap = tapRef.current;
                tapRef.current = null;
                if (tap && !tap.moved && zoomable && event.pointerType === 'touch') {
                  tapped({ x: event.clientX, y: event.clientY }, event.timeStamp);
                }
              }}
              onPointerCancel={(event) => {
                const pointers = pointersRef.current;
                if (!pointers.delete(event.pointerId)) return;
                if (gestureRef.current === 'swipe') {
                  startRef.current = null;
                  if (dragRef.current.x || dragRef.current.y) beginGlide(0, 0);
                }
                if (pointers.size === 0) {
                  gestureRef.current = null;
                  tapRef.current = null;
                }
              }}
            >
              {/*
                The layer that moves, rather than the photo on its own. The
                neighbours sit one stage to either side, so dragging carries
                the picture you are leaving and the one you are heading for
                together and you can see where you are going.

                Both are rendered as soon as the viewer opens, not when a drag
                starts: that is what fetches their thumbs, so the peek has
                something to show at the first pixel of movement instead of
                starting a request there.
              */}
              <div
                className="absolute inset-0"
                style={{
                  transform: offset ? `translateX(${offset}px)` : undefined,
                  transition: glide && !reducedMotion ? 'transform 240ms ease-out' : undefined,
                }}
                onTransitionEnd={(event) => {
                  // Only its own: the zoom layer inside ends transitions too.
                  if (event.target === event.currentTarget && event.propertyName === 'transform')
                    settle();
                }}
              >
                {peek(prevPhoto, 'prev')}
                <div
                  className="absolute inset-0 flex items-center justify-center"
                  style={{
                    transform: zoomed
                      ? `translate(${zoom.x}px, ${zoom.y}px) scale(${zoom.scale})`
                      : undefined,
                    transition: zoomGlide && !reducedMotion ? 'transform 200ms ease' : undefined,
                  }}
                >
                  {photo.kind === 'video' ? (
                    <VideoStage photo={photo} box={viewerImageBox(photo, stageBox)} />
                  ) : (
                    <img
                      key={photo.id}
                      ref={imgRef}
                      src={src}
                      alt={photoViewerAlt(photo, t, intl)}
                      draggable={false}
                      // `max-h-full`, not a viewport height minus a guess at the
                      // chrome. It used to be `min(100%, calc(100dvh - 12rem))`,
                      // and the 12rem was the old portrait layout measured once by
                      // hand: header, the date on its own row, the position line
                      // and the padding. On a phone in landscape that reserved
                      // 192px of a 393px viewport and capped the photo at 201px
                      // inside a stage 301px tall — the chrome had already moved
                      // out of the way and the constant had not heard about it.
                      //
                      // The stage is `flex-1` between the header and the bottom of
                      // the dialog, so its height already *is* what is left over,
                      // whichever layout is on screen and however much browser
                      // chrome is showing. Measuring against it needs no constant
                      // to keep in sync, and the stage clips anyway.
                      className={`max-h-full max-w-full rounded-2xl object-contain shadow-lift ${
                        !reducedMotion && motion === 'navigating' ? 'photo-crossfade' : ''
                      }`}
                      style={{
                        transform: imageTransform,
                        // The size the original will be drawn at, given to the
                        // thumbnail as well: see viewerImageBox.
                        ...(imageBox ? boxStyle(imageBox) : null),
                      }}
                      onError={() => {
                        if (src !== preview) setSrc(preview);
                      }}
                    />
                  )}
                </div>
                {peek(nextPhoto, 'next')}
              </div>
              {/*
                Over the photo rather than under the stage: the stage is what
                is left between the header and the bottom of the dialog, and a
                row of its own would take height from the picture on every
                screen to say something a reader asks for occasionally. The
                caption is one line however deep the path is, with the whole
                of it in the tooltip.
              */}
              {fileLocation && (
                <div className="viewer-location pointer-events-none absolute inset-x-0 bottom-0 flex justify-center px-3 pb-2">
                  {/*
                    The pill takes pointer events back, so resting on it shows
                    the whole path as a tooltip — a title on an element the
                    pointer cannot reach never opens one. A drag that starts
                    here still drags: the event bubbles to the stage, which is
                    where the gesture handlers are.
                  */}
                  <p
                    data-viewer-location
                    title={fileLocation}
                    className="pointer-events-auto max-w-full truncate rounded-full bg-black/60 px-3 py-1 text-[11px] text-white/90"
                  >
                    {fileLocation}
                  </p>
                </div>
              )}
            </div>
            <button
              type="button"
              onClick={() => go(1)}
              disabled={!canNext}
              className="viewer-step grid h-11 w-11 min-h-11 min-w-11 shrink-0 self-center place-items-center rounded-full bg-white/10 text-white transition duration-200 hover:bg-white/20 disabled:opacity-30"
              aria-label={t('photo.next')}
            >
              <ChevronRightIcon className="h-5 w-5" />
            </button>
          </div>

          {showPosition && (
            <p
              id="viewer-position"
              className="shrink-0 text-center text-xs text-white/80"
              role="status"
            >
              {t('photo.position', { index: index + 1, total: photos.length })}
            </p>
          )}
        </div>
      </div>

      {albumPickerOpen && (
        <>
          <div
            className="fixed inset-0 z-[55] bg-black/40"
            aria-hidden
            onClick={() => setAlbumPickerOpen(false)}
          />
          <PhotoActionsMenu
            photo={photo}
            albums={albums}
            onClose={() => setAlbumPickerOpen(false)}
            onToggleFavorite={onToggleFavorite}
            onAddToAlbum={onAddToAlbum}
          />
        </>
      )}
    </>
  );
}

function lastIndex<T>(list: T[]): number {
  return list.length - 1;
}

/**
 * An image's computed box as inline style, with the `max-*` caps lifted.
 *
 * The classes cap at the stage, which is right for an image laid out the way
 * it is drawn. A turned one is laid out unturned, so its width is measured
 * against the stage's *height* (rotatedFit) and `max-w-full` would cut it
 * down to the stage's width: `object-contain` then letterboxes the photo
 * inside that, and a landscape photo on an upright phone comes out a third
 * smaller than the glass allows. The box already fits the stage, so the caps
 * only ever got in the way.
 */
function boxStyle(box: { width: number; height: number }) {
  return {
    width: `${box.width}px`,
    height: `${box.height}px`,
    maxWidth: 'none',
    maxHeight: 'none',
  };
}
