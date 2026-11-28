import { useState } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import type { IndexFailure } from '../lib/api';
import { indexProgress, shouldPoll, type IndexStatus } from '../lib/indexStatus';
import { InfoIcon } from './icons';

/**
 * Live progress for a scan started from the Folders page (ADR 0023).
 *
 * The coordinator runs one job for the whole library ([0020]), not one per
 * folder, so this sits at the top of the page rather than on the card whose
 * button was pressed — a scan triggered by one folder reports on all of them.
 */
export function ScanProgress({
  status,
  onStop,
  stopping,
  failures,
  failuresLoading,
  failuresError,
  onShowFailures,
}: {
  status?: IndexStatus;
  /** Withheld unless a run is in flight to stop (ADR 0004). */
  onStop?: () => void;
  stopping?: boolean;
  /**
   * What the last run could not read (ADR 0023). Fetched by the page rather
   * than here, like `status` — this component renders what it is handed, and
   * stays testable without a query client.
   */
  failures?: IndexFailure[];
  failuresLoading?: boolean;
  failuresError?: boolean;
  /** Called when the list is opened or closed, so the page can fetch it the
   * first time rather than alongside every status poll. */
  onShowFailures?: (open: boolean) => void;
}) {
  const { t, intl } = useI18n();
  // Asked for, not fetched alongside the count: the list is a handful of rows
  // nobody needs until they want to know which files (ADR 0023).
  const [showFailures, setShowFailures] = useState(false);
  const toggleFailures = () => {
    const next = !showFailures;
    setShowFailures(next);
    onShowFailures?.(next);
  };
  if (!status) return null;

  const running = shouldPoll(status);
  const failed = status.status === 'failed';
  const finished = status.status === 'complete' || status.status === 'complete_with_errors';
  if (!running && !failed && !finished) return null;

  const percent = indexProgress(status);
  const num = (value: number) => new Intl.NumberFormat(intl).format(value);

  return (
    <section
      aria-labelledby="scan-progress-title"
      data-scan-progress
      className="grid gap-2 rounded-xl bg-surface/70 p-4"
    >
      <div className="flex items-baseline justify-between gap-3">
        <h2 id="scan-progress-title" className="font-medium text-plum">
          {running ? t('scan.title') : failed ? t('scan.stopped') : t('scan.done')}
        </h2>
        {running && status.discovered > 0 && (
          <p className="shrink-0 text-xs text-ink">{num(percent)}%</p>
        )}
      </div>

      {/* aria-live so the counts are announced as they climb, rather than
          leaving a screen reader on "Scanning" for several minutes. */}
      <p role="status" aria-live="polite" className="text-sm text-ink">
        {running && status.status === 'queued' && t('scan.queued')}
        {running && status.status === 'running' && status.discovered === 0 && t('scan.looking')}
        {running &&
          status.status === 'running' &&
          status.discovered > 0 &&
          t('scan.counted', {
            processed: num(status.processed),
            discovered: num(status.discovered),
          })}
        {finished &&
          t('scan.summary', { indexed: num(status.indexed), skipped: num(status.skipped) })}
        {failed && (status.error || t('scan.stopped'))}
      </p>

      {running && (
        <div
          role="progressbar"
          aria-label={t('scan.progress')}
          // Indeterminate until discovery has counted something: a bar at 0%
          // for the whole walk reads as stuck rather than as working.
          aria-valuenow={status.discovered > 0 ? percent : undefined}
          aria-valuemin={0}
          aria-valuemax={100}
          className="h-1.5 overflow-hidden rounded-full bg-cream"
        >
          <div
            className="h-full rounded-full bg-plum transition-[width] duration-300 ease-out motion-reduce:transition-none"
            style={{ width: status.discovered > 0 ? `${percent}%` : '15%' }}
          />
        </div>
      )}

      {status.failed > 0 && (
        <div className="grid gap-2">
          <p className="flex items-center gap-1.5 text-xs text-ink">
            {t('scan.failedCount', { count: status.failed })}
            <button
              type="button"
              onClick={toggleFailures}
              aria-expanded={showFailures}
              aria-controls="scan-failures"
              aria-label={t('scan.whichFailed')}
              title={t('scan.whichFailed')}
              className="grid h-6 w-6 shrink-0 place-items-center rounded-full text-plum transition duration-200 hover:bg-cream active:scale-95"
            >
              <InfoIcon className="h-4 w-4" />
            </button>
          </p>

          {showFailures && (
            <div id="scan-failures" className="grid gap-1.5">
              {failuresLoading && (
                <p className="text-xs text-ink" role="status">
                  {t('scan.failuresLoading')}
                </p>
              )}
              {failuresError && (
                <p className="text-xs text-plum" role="alert">
                  {t('scan.failuresUnavailable')}
                </p>
              )}
              {!failuresLoading && !failuresError && failures?.length === 0 && (
                <p className="text-xs text-ink">{t('scan.failuresGone')}</p>
              )}
              {/* The path first and the reason under it: the path is what a
                  reader goes looking for, and the reason is often long. */}
              <ul className="grid gap-1.5">
                {(failures ?? []).map((failure) => (
                  <li key={failure.path} className="grid gap-0.5 rounded-lg bg-cream/70 px-3 py-2">
                    <p className="break-all font-medium text-plum">
                      {failure.kind === 'source'
                        ? t('scan.failedFolder', { path: failure.path })
                        : failure.path}
                    </p>
                    {failure.error && <p className="break-words text-ink">{failure.error}</p>}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}

      {running && onStop && (
        <div className="flex">
          <button
            type="button"
            onClick={onStop}
            disabled={stopping}
            className="min-h-10 rounded-full bg-cream px-4 text-sm font-medium text-plum disabled:opacity-50"
          >
            {stopping ? t('scan.stopping') : t('scan.stop')}
          </button>
        </div>
      )}
    </section>
  );
}
