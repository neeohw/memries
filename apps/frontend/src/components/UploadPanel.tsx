import { useI18n } from '../i18n/I18nProvider';
import { useUploads, type UploadItem } from '../hooks/useUploads';
import { CheckIcon, CloseIcon } from './icons';

/**
 * Per-file progress and a per-file error list (ADR 0033). Stays until the
 * reader closes it, so a refusal is not missed while looking elsewhere.
 */
export function UploadPanel() {
  const { t } = useI18n();
  const { items, busy, clear, cancel } = useUploads();
  if (items.length === 0) return null;
  const done = items.filter((item) => item.state === 'added' || item.state === 'duplicate').length;
  const failed = items.filter((item) => item.state === 'failed').length;
  const finishedCount = done + failed;

  return (
    <section
      aria-label={t('upload.panelTitle')}
      className="fixed bottom-20 right-3 z-50 flex max-h-[60dvh] w-[min(22rem,calc(100vw-1.5rem))] flex-col overflow-hidden rounded-2xl bg-surface text-plum shadow-xl min-[800px]:bottom-4"
    >
      <header className="flex items-center justify-between gap-2 px-4 pb-2 pt-3">
        <div>
          <h2 className="font-medium">{t('upload.panelTitle')}</h2>
          <p className="text-xs text-ink" aria-live="polite">
            {t('upload.summary', { done, total: items.length })}
            {failed > 0 && ` · ${t('upload.failedCount', { count: failed })}`}
          </p>
        </div>
        {!busy && finishedCount > 0 && (
          <button
            type="button"
            onClick={clear}
            aria-label={t('upload.close')}
            title={t('upload.close')}
            className="grid h-9 w-9 place-items-center rounded-full text-ink hover:bg-cream hover:text-plum"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        )}
      </header>
      <ul className="min-h-0 flex-1 overflow-y-auto px-4 pb-2">
        {items.map((item) => (
          <UploadRow key={item.id} item={item} onCancel={() => cancel(item.id)} />
        ))}
      </ul>
      {!busy && done > 0 && <p className="px-4 pb-3 text-xs text-ink">{t('upload.albumNote')}</p>}
    </section>
  );
}

const cancellable = new Set(['queued', 'uploading', 'paused', 'interrupted']);

function UploadRow({ item, onCancel }: { item: UploadItem; onCancel: () => void }) {
  const { t } = useI18n();
  const label =
    item.state === 'failed'
      ? t(`upload.error.${item.error ?? 'failed'}`)
      : t(`upload.state.${item.state}`);
  return (
    <li className="py-1.5" data-state={item.state}>
      <div className="flex items-center gap-2 text-sm">
        <span className="min-w-0 flex-1 truncate" title={item.name}>
          {item.name}
        </span>
        {item.state === 'added' && <CheckIcon className="h-4 w-4 shrink-0" />}
        {cancellable.has(item.state) && (
          <button
            type="button"
            onClick={onCancel}
            aria-label={t('upload.cancelNamed', { name: item.name })}
            title={t('upload.cancel')}
            className="grid h-7 w-7 shrink-0 place-items-center rounded-full text-ink hover:bg-cream hover:text-plum"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        )}
      </div>
      <p className={`text-xs ${item.state === 'failed' ? 'text-plum' : 'text-ink'}`}>{label}</p>
      {(item.state === 'uploading' || item.state === 'paused') && (
        <div
          className="mt-1 h-1 overflow-hidden rounded-full bg-cream"
          role="progressbar"
          aria-label={item.name}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(item.progress * 100)}
        >
          <div
            className="h-full bg-plum"
            style={{ width: `${Math.round(item.progress * 100)}%` }}
          />
        </div>
      )}
    </li>
  );
}
