import { useEffect, useMemo, useState } from 'react';
import type { EachResult } from '../hooks/useEdits';
import { PhotoSelectionProvider, useSelectionState } from '../hooks/usePhotoSelection';
import { useViewportWidth } from '../hooks/useViewportWidth';
import { useI18n } from '../i18n/I18nProvider';
import type { TrashedPhoto } from '../lib/api';
import { compactThumbSize, thumbUrl } from '../lib/photoSrc';
import { ChevronLeftIcon, CloseIcon, TrashIcon } from './icons';
import { PageHeader } from './PageHeader';
import { PhotoGrid } from './PhotoGrid';

type Batch = { ids: string[]; onProgress?: (done: number) => void };

/**
 * Deleted items as a tile on the Folders page (ADR 0035), drawn like an
 * Album's card: one cover, a name and a count. Opening it shows the items.
 */
export function TrashCard({
  items,
  loading,
  onOpen,
}: {
  items: TrashedPhoto[];
  loading: boolean;
  onOpen: () => void;
}) {
  const { t } = useI18n();
  const coverSize = compactThumbSize(useViewportWidth());
  const cover = items[0]?.photo;
  const count = loading ? '' : t('trash.items', { count: items.length });

  return (
    <article data-trash-card className="album-card group relative overflow-hidden rounded-xl">
      <button
        type="button"
        onClick={onOpen}
        aria-label={t('trash.open', { count })}
        className="block w-full text-left transition duration-200 active:scale-[0.99]"
      >
        <div className="relative aspect-[4/3] overflow-hidden rounded-xl bg-blush/50">
          {cover ? (
            <img
              src={thumbUrl(cover.id, coverSize, cover.hash)}
              alt=""
              className="h-full w-full object-cover opacity-70 grayscale transition duration-300 group-hover:scale-[1.03]"
            />
          ) : (
            <div className="grid h-full place-items-center text-peach">
              <TrashIcon className="h-8 w-8" />
            </div>
          )}
        </div>
        <div className="px-1 py-2">
          <p className="truncate text-sm font-semibold text-plum">{t('trash.heading')}</p>
          <p className="mt-0.5 text-xs text-ink">{count || ' '}</p>
        </div>
      </button>
    </article>
  );
}

/**
 * The deleted items themselves, as a grid like an Album's (ADR 0035). A tap
 * selects rather than opens: the file has left its Folder, so there is
 * nothing for the viewer to play, and what an admin does here is pick items
 * to restore or to delete now. Deleting now asks a second time, because that
 * one removes the files from the disk.
 */
export function TrashPage({
  items,
  loading,
  loadError,
  onBack,
  onRestore,
  onPurge,
}: {
  items: TrashedPhoto[];
  loading: boolean;
  loadError: boolean;
  onBack: () => void;
  onRestore: (batch: Batch) => Promise<EachResult>;
  onPurge: (batch: Batch) => Promise<EachResult>;
}) {
  const { t } = useI18n();
  const photos = useMemo(() => items.map((item) => item.photo), [items]);
  const ids = useMemo(() => photos.map((photo) => photo.id), [photos]);
  const selection = useSelectionState(ids);
  const [confirming, setConfirming] = useState(false);
  const [running, setRunning] = useState<{
    action: 'restore' | 'purge';
    done: number;
    count: number;
  } | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Items leave the list as they are restored or removed; drop them from the
  // selection with them, so the count never names something no longer shown.
  const { selected, toggle } = selection;
  useEffect(() => {
    for (const id of selected) if (!ids.includes(id)) toggle(id);
  }, [ids, selected, toggle]);

  useEffect(() => {
    if (!selection.active || running) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        selection.clear();
        setConfirming(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [selection, running]);

  const run = async (action: 'restore' | 'purge') => {
    const chosen = selection.ids;
    setError(null);
    setConfirming(false);
    setRunning({ action, done: 0, count: chosen.length });
    try {
      const batch = {
        ids: chosen,
        onProgress: (done: number) => setRunning({ action, done, count: chosen.length }),
      };
      const result = await (action === 'restore' ? onRestore(batch) : onPurge(batch));
      if (result.failed.length > 0) {
        setError(
          t('trash.failed', { count: result.failed.length, message: result.failed[0].message }),
        );
      }
      selection.clear();
    } catch (err) {
      setError(t('edit.failed', { message: err instanceof Error ? err.message : String(err) }));
    } finally {
      setRunning(null);
    }
  };

  const soonest = items.length > 0 ? Math.min(...items.map((item) => item.daysLeft)) : null;
  const iconButton =
    'grid h-10 w-10 shrink-0 place-items-center rounded-full text-ink transition duration-200 hover:bg-surface/70 hover:text-plum active:scale-95 disabled:opacity-40';

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {selection.active ? (
        <div
          data-trash-selection-bar
          role="toolbar"
          aria-label={t('trash.toolbar')}
          className="relative z-20 flex flex-wrap items-center gap-2 px-3 py-2 min-[640px]:px-5"
        >
          <button
            type="button"
            onClick={() => {
              selection.clear();
              setConfirming(false);
            }}
            disabled={running !== null}
            aria-label={t('selection.clear')}
            title={t('selection.clear')}
            className={iconButton}
          >
            <CloseIcon className="h-5 w-5" />
          </button>
          <p aria-live="polite" className="min-w-0 flex-1 truncate text-sm font-medium text-plum">
            {running
              ? t(running.action === 'restore' ? 'trash.restoring' : 'trash.purging', {
                  done: running.done,
                  count: running.count,
                })
              : confirming
                ? t('trash.purgeQuestion')
                : t('selection.count', { count: selection.count })}
          </p>
          {confirming ? (
            <>
              <button
                type="button"
                onClick={() => void run('purge')}
                className="min-h-10 shrink-0 rounded-full bg-plum px-4 text-sm font-medium text-cream"
              >
                {t('trash.purgeConfirm')}
              </button>
              <button
                type="button"
                onClick={() => setConfirming(false)}
                className="min-h-10 shrink-0 rounded-full px-3 text-sm font-medium text-ink hover:text-plum"
              >
                {t('edit.cancel')}
              </button>
            </>
          ) : (
            !running && (
              <>
                {selection.count < ids.length && (
                  <button
                    type="button"
                    onClick={selection.selectAll}
                    className="min-h-10 shrink-0 rounded-full px-3 text-sm font-medium text-ink hover:text-plum"
                  >
                    {t('trash.selectAll')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => void run('restore')}
                  className="min-h-10 shrink-0 rounded-full bg-cream px-4 text-sm font-medium text-plum ring-1 ring-plum/10"
                >
                  {t('trash.restore')}
                </button>
                <button
                  type="button"
                  onClick={() => setConfirming(true)}
                  className="min-h-10 shrink-0 rounded-full px-3 text-sm font-medium text-ink hover:text-plum"
                >
                  {t('trash.purge')}
                </button>
              </>
            )
          )}
        </div>
      ) : (
        <PageHeader
          title={t('trash.heading')}
          meta={items.length > 0 ? t('trash.items', { count: items.length }) : undefined}
          leading={
            <button
              type="button"
              onClick={onBack}
              aria-label={t('trash.back')}
              title={t('trash.back')}
              className={iconButton}
            >
              <ChevronLeftIcon className="h-5 w-5" />
            </button>
          }
          actions={
            items.length > 0 ? (
              <button
                type="button"
                onClick={selection.selectAll}
                className="min-h-10 shrink-0 rounded-full px-3 text-sm font-medium text-ink transition duration-200 hover:bg-surface/70 hover:text-plum"
              >
                {t('trash.selectAll')}
              </button>
            ) : undefined
          }
        />
      )}

      <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-8 min-[640px]:px-5">
        <p className="mb-3 max-w-2xl text-sm leading-relaxed text-ink">
          {t('trash.intro', { days: 60 })}{' '}
          {soonest !== null &&
            (soonest === 0 ? t('trash.soonestToday') : t('trash.soonest', { count: soonest }))}
        </p>
        {error && (
          <p role="alert" className="mb-3 text-sm text-plum">
            {error}
          </p>
        )}
        {loading && (
          <p className="mt-10 text-center text-sm text-ink" role="status">
            {t('app.loading')}
          </p>
        )}
        {loadError && (
          <p role="alert" className="mt-10 text-center text-sm text-plum">
            {t('trash.loadError')}
          </p>
        )}
        {!loading && !loadError && items.length === 0 && (
          <p className="mt-10 text-center text-sm text-ink" role="status">
            {t('trash.empty')}
          </p>
        )}
        <PhotoSelectionProvider value={selection}>
          <PhotoGrid
            photos={photos}
            granularity="year"
            onOpen={(photo) => {
              if (!running) selection.toggle(photo.id);
            }}
          />
        </PhotoSelectionProvider>
      </div>
    </div>
  );
}
