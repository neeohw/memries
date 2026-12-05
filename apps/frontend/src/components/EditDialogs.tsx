import { useState } from 'react';
import type { ReactNode } from 'react';
import type { MediaKind } from '../lib/selection';
import { useI18n } from '../i18n/I18nProvider';

/**
 * A small modal over everything, the viewer included: the two questions an
 * admin is asked before a file on the disk changes (ADR 0035).
 */
function Modal({
  labelledBy,
  onClose,
  children,
}: {
  labelledBy: string;
  onClose: () => void;
  children: ReactNode;
}) {
  return (
    <div data-edit-dialog className="fixed inset-0 z-[80] grid place-items-center p-4">
      <div className="absolute inset-0 bg-black/50" aria-hidden onClick={onClose} />
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby={labelledBy}
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            // The viewer underneath closes on Escape too; this one goes first.
            event.stopPropagation();
            onClose();
          }
        }}
        className="relative w-full max-w-sm rounded-3xl bg-surface p-5 text-plum shadow-lift"
      >
        {children}
      </div>
    </div>
  );
}

const buttonClass =
  'min-h-11 rounded-full px-4 text-sm font-medium transition duration-200 active:scale-95 disabled:opacity-50';

const deleteTitles = {
  photo: 'edit.deleteTitle',
  video: 'edit.deleteTitleVideo',
  mixed: 'edit.deleteTitleMixed',
} as const;

/** Asks before photos are deleted, saying they can be restored for a while. */
export function ConfirmDeleteDialog({
  count,
  kind = 'photo',
  days,
  busy,
  error,
  onConfirm,
  onCancel,
}: {
  count: number;
  kind?: MediaKind;
  days: number;
  busy: boolean;
  error?: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  return (
    <Modal labelledBy="confirm-delete-title" onClose={onCancel}>
      <h2 id="confirm-delete-title" className="font-display text-xl font-semibold">
        {t(deleteTitles[kind], { count })}
      </h2>
      <p className="mt-2 text-sm text-ink">{t('edit.deleteBody', { days })}</p>
      {error && (
        <p role="alert" className="mt-3 text-sm text-plum">
          {t('edit.failed', { message: error })}
        </p>
      )}
      <div className="mt-5 flex justify-end gap-2">
        <button
          type="button"
          autoFocus
          onClick={onCancel}
          className={`${buttonClass} bg-cream text-plum`}
        >
          {t('edit.cancel')}
        </button>
        <button
          type="button"
          onClick={onConfirm}
          disabled={busy}
          className={`${buttonClass} bg-plum text-cream`}
        >
          {busy ? t('edit.deleting') : t('edit.delete')}
        </button>
      </div>
    </Modal>
  );
}

/** The capture time as the timeline shows it, to the minute. */
export function DateDialog({
  takenAt,
  busy,
  error,
  onSave,
  onCancel,
}: {
  /** The photo's wall clock, "2024-05-04T18:30:00". */
  takenAt: string;
  busy: boolean;
  error?: string;
  onSave: (local: string) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [value, setValue] = useState(takenAt.slice(0, 16));
  return (
    <Modal labelledBy="date-title" onClose={onCancel}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (value) onSave(value);
        }}
      >
        <h2 id="date-title" className="font-display text-xl font-semibold">
          {t('edit.dateTitle')}
        </h2>
        <p className="mt-2 text-sm text-ink">{t('edit.dateHelp')}</p>
        <label className="mt-4 block text-sm font-medium">
          {t('edit.dateLabel')}
          <input
            type="datetime-local"
            required
            autoFocus
            value={value}
            onChange={(event) => setValue(event.target.value)}
            className="mt-1 block min-h-11 w-full rounded-xl border border-plum/20 bg-cream px-3 text-plum"
          />
        </label>
        {error && (
          <p role="alert" className="mt-3 text-sm text-plum">
            {t('edit.failed', { message: error })}
          </p>
        )}
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={onCancel} className={`${buttonClass} bg-cream text-plum`}>
            {t('edit.cancel')}
          </button>
          <button
            type="submit"
            disabled={busy || !value}
            className={`${buttonClass} bg-plum text-cream`}
          >
            {busy ? t('edit.saving') : t('edit.save')}
          </button>
        </div>
      </form>
    </Modal>
  );
}
