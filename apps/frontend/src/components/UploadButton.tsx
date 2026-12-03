import { useRef } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import { useUploads } from '../hooks/useUploads';
import { UPLOAD_ACCEPT } from '../lib/upload';
import { UploadIcon } from './icons';

/**
 * Opens the file picker. Every reader may upload, so this sits beside the
 * theme toggle rather than behind the gear (ADR 0033, ADR 0024). Absent until
 * an admin has chosen a Folder to receive uploads: a button that can only
 * answer "uploads are off" is worse than none.
 */
export function UploadButton() {
  const { t } = useI18n();
  const { enabled, add } = useUploads();
  const input = useRef<HTMLInputElement>(null);
  if (!enabled) return null;
  return (
    <>
      <button
        type="button"
        onClick={() => input.current?.click()}
        aria-label={t('upload.button')}
        title={t('upload.button')}
        className="grid h-11 w-11 place-items-center rounded-full text-ink transition duration-200 hover:bg-surface/70 hover:text-plum active:scale-95"
      >
        <UploadIcon className="h-5 w-5" />
      </button>
      <input
        ref={input}
        type="file"
        multiple
        accept={UPLOAD_ACCEPT}
        className="hidden"
        data-testid="upload-input"
        onChange={(event) => {
          if (event.target.files) add(event.target.files);
          // Cleared so choosing the same file again is still a change.
          event.target.value = '';
        }}
      />
    </>
  );
}
