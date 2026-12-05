import { useState } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import type { TrashedPhoto } from '../lib/api';
import { formatCompactDate } from '../lib/formatDate';

/**
 * Deleted items, on the admin page (ADR 0035): what was deleted, when it goes
 * for good, and the way back. Deleting one for good asks a second time,
 * because that one removes the file from the disk.
 */
export function TrashView({
  items,
  loading,
  loadError,
  onRestore,
  onPurge,
}: {
  items: TrashedPhoto[];
  loading: boolean;
  loadError: boolean;
  onRestore: (id: string) => Promise<unknown>;
  onPurge: (id: string) => Promise<unknown>;
}) {
  const { t, intl } = useI18n();
  const [busy, setBusy] = useState<{ id: string; action: 'restore' | 'purge' } | null>(null);
  const [confirming, setConfirming] = useState<string | null>(null);
  const [error, setError] = useState<{ id: string; message: string } | null>(null);

  const run = async (id: string, action: 'restore' | 'purge') => {
    setBusy({ id, action });
    setError(null);
    try {
      await (action === 'restore' ? onRestore(id) : onPurge(id));
      setConfirming(null);
    } catch (err) {
      setError({ id, message: err instanceof Error ? err.message : String(err) });
    } finally {
      setBusy(null);
    }
  };

  return (
    <section aria-labelledby="trash-heading" className="mx-auto w-full max-w-3xl px-4 pb-10">
      <h2 id="trash-heading" className="font-display text-xl font-semibold text-plum">
        {t('trash.heading')}
      </h2>
      <p className="mt-1 text-sm text-ink">{t('trash.intro', { days: 60 })}</p>
      {loading && <p className="mt-4 text-sm text-ink">{t('app.loading')}</p>}
      {loadError && (
        <p role="alert" className="mt-4 text-sm text-plum">
          {t('trash.loadError')}
        </p>
      )}
      {!loading && !loadError && items.length === 0 && (
        <p className="mt-4 text-sm text-ink">{t('trash.empty')}</p>
      )}
      <ul className="mt-4 grid gap-2">
        {items.map((item) => {
          const id = item.photo.id;
          const days = item.daysLeft;
          const mine = busy?.id === id;
          return (
            <li
              key={id}
              data-trash-item={id}
              className="flex items-center gap-3 rounded-2xl bg-surface p-2 pr-3"
            >
              <img
                src={item.photo.thumbnailUrl}
                alt=""
                className="h-14 w-14 shrink-0 rounded-xl bg-cream object-cover"
              />
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium text-plum" title={item.fromPath}>
                  {item.fromPath}
                </p>
                <p className="text-xs text-ink">
                  {formatCompactDate(item.photo.takenAt, intl)} ·{' '}
                  {days === 0 ? t('trash.expiresToday') : t('trash.expires', { count: days })}
                </p>
                {error?.id === id && (
                  <p role="alert" className="text-xs text-plum">
                    {t('edit.failed', { message: error.message })}
                  </p>
                )}
                {confirming === id && (
                  <p className="text-xs text-plum">{t('trash.purgeQuestion')}</p>
                )}
              </div>
              {confirming === id ? (
                <>
                  <button
                    type="button"
                    onClick={() => void run(id, 'purge')}
                    disabled={mine}
                    className="min-h-10 shrink-0 rounded-full bg-plum px-3 text-sm font-medium text-cream disabled:opacity-50"
                  >
                    {t('trash.purgeConfirm')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirming(null)}
                    className="min-h-10 shrink-0 rounded-full px-3 text-sm text-ink hover:text-plum"
                  >
                    {t('edit.cancel')}
                  </button>
                </>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={() => void run(id, 'restore')}
                    disabled={busy !== null}
                    className="min-h-10 shrink-0 rounded-full bg-cream px-3 text-sm font-medium text-plum disabled:opacity-50"
                  >
                    {mine && busy?.action === 'restore' ? t('trash.restoring') : t('trash.restore')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirming(id)}
                    disabled={busy !== null}
                    className="min-h-10 shrink-0 rounded-full px-3 text-sm text-ink hover:text-plum disabled:opacity-50"
                  >
                    {t('trash.purge')}
                  </button>
                </>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
