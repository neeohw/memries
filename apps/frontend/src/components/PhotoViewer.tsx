import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion';
import { formatCompactDate, formatDayLabel, formatTime } from '../lib/formatDate';
import { photoViewerAlt } from '../lib/photoName';
import { VideoStage } from './VideoStage';
import { viewerFallbackSrc } from '../lib/photoSrc';
import { resolveViewerGesture } from '../lib/viewerGesture';
import { rotatedFit, shouldRotatePhoto } from '../lib/viewerRotation';
import type { Album, Photo } from '../models/photo';
import {
  AlbumIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CloseIcon,
  HeartIcon,
  NewTabIcon,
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
  const stageRef = useRef<HTMLDivElement | null>(null);
  const [stageBox, setStageBox] = useState({ w: 0, h: 0 });
  const favoriteLabel = photo?.favorite
    ? t('selection.removeFromFavorites')
    : t('selection.addToFavorites');
  const nextSrc = photo?.imageUrl ?? '';
  const imageIdentity = `${photo?.id ?? ''}:${nextSrc}`;
  const [src, setSrc] = useState(nextSrc);
  const [seenImageIdentity, setSeenImageIdentity] = useState(imageIdentity);
  const [albumPickerOpen, setAlbumPickerOpen] = useState(false);
  const [motion, setMotion] = useState<ViewerMotion>(reducedMotion ? 'reduced' : 'opening');
  const [motionPhotoId, setMotionPhotoId] = useState(photo?.id);

  if (seenImageIdentity !== imageIdentity) {
    setSeenImageIdentity(imageIdentity);
    setSrc(nextSrc);
    setAlbumPickerOpen(false);
  }

  if (photo?.id !== motionPhotoId) {
    setMotionPhotoId(photo?.id);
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
    const willRotate = shouldRotatePhoto(photos[index], {
      w: window.innerWidth,
      h: window.innerHeight,
    });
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

  const canPrev = index > 0;
  const canNext = index < photos.length - 1;
  // Constant: the backdrop used to thin out as the photo was dragged down
  // towards being dismissed, and there is no dismiss to telegraph any more.
  const backdrop = 0.8;
  // Sideways only. A vertical drag moves nothing, so there is nothing to snap
  // back from and no suggestion that letting go would do something.
  const dragTransform = drag.x ? `translateX(${drag.x}px)` : undefined;

  // A quarter turn for a photo the screen is the wrong shape for, so a
  // landscape photo on an upright phone uses the long axis of the glass.
  const rotated = shouldRotatePhoto(photo, {
    w: stageBox.w || window.innerWidth,
    h: stageBox.h || window.innerHeight,
  });
  const fit = rotated && stageBox.w && stageBox.h ? rotatedFit(stageBox) : null;
  // The rotation goes last, so it is applied first and the drag's translation
  // stays in screen coordinates — a sideways swipe moves the photo sideways on
  // the glass whichever way the picture is facing.
  const imageTransform = rotated
    ? `${dragTransform ? `${dragTransform} ` : ''}rotate(90deg)`
    : dragTransform;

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
              onPointerDown={(event) => {
                if (closingRef.current) return;
                startRef.current = { x: event.clientX, y: event.clientY };
                event.currentTarget.setPointerCapture(event.pointerId);
              }}
              onPointerMove={(event) => {
                if (!startRef.current) return;
                const next = {
                  x: event.clientX - startRef.current.x,
                  y: event.clientY - startRef.current.y,
                };
                dragRef.current = next;
                setDrag(next);
              }}
              onPointerUp={() => {
                const gesture = resolveViewerGesture(dragRef.current.x, dragRef.current.y);
                if (gesture === 'next') go(1);
                else if (gesture === 'prev') go(-1);
                startRef.current = null;
                dragRef.current = { x: 0, y: 0 };
                setDrag({ x: 0, y: 0 });
              }}
              onPointerCancel={() => {
                startRef.current = null;
                dragRef.current = { x: 0, y: 0 };
                setDrag({ x: 0, y: 0 });
              }}
            >
              {photo.kind === 'video' ? (
                <VideoStage photo={photo} />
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
                    // A turned element is measured in its own unturned box, so
                    // the limits swap to fill the stage after the turn.
                    ...(fit
                      ? { maxWidth: `${fit.maxWidth}px`, maxHeight: `${fit.maxHeight}px` }
                      : null),
                  }}
                  onError={() => {
                    const fallback = viewerFallbackSrc(photo);
                    if (src !== fallback) setSrc(fallback);
                  }}
                />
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
