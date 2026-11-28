import { useEffect } from 'react';
import { useI18n } from '../i18n/I18nProvider';
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion';
import { MemriesLogo } from './Logo';

/**
 * The curtain over the library while its first page arrives.
 *
 * It used to be the index screen: it reported the run's phase, its counts, its
 * errors, and it started one. None of that is its job any more. A run is
 * started, watched and stopped on the Folders page, where the Sources it walks
 * are configured (ADR 0004), and a reader waiting to see their photos has no
 * use for a line about a scan they did not ask for and cannot act on.
 *
 * So it says one thing and gets out of the way. It takes no status, which is
 * also what stops it from ever holding a reader on a dead end: the only thing
 * it waits for is the library's first page.
 */
export function IndexingScreen({ leaving, onExited }: { leaving: boolean; onExited: () => void }) {
  const { t } = useI18n();
  const reducedMotion = usePrefersReducedMotion();

  useEffect(() => {
    if (!leaving) return;
    if (reducedMotion) {
      onExited();
      return;
    }
    const timer = window.setTimeout(onExited, 420);
    return () => window.clearTimeout(timer);
  }, [leaving, reducedMotion, onExited]);

  return (
    <div
      // `pointer-events-none` once it starts fading: for the 420ms between the
      // fade and the unmount this is a full-screen z-40 overlay, and without
      // it a click in that window lands on something invisible and is lost.
      className={`fixed inset-0 z-40 grid place-items-center bg-cream px-6 text-plum transition-opacity duration-300 ease-out ${
        leaving && !reducedMotion ? 'pointer-events-none opacity-0' : 'opacity-100'
      }`}
      data-indexing-splash
      role="status"
      aria-live="polite"
      aria-busy={!leaving}
    >
      <div className="flex w-full max-w-sm flex-col items-center text-center">
        {/* The mark sits still inside the ring that turns: the thing being
            waited for is the library, and the logo is what it is. */}
        <div className="relative grid h-20 w-20 place-items-center" aria-hidden>
          <span className="index-spin absolute inset-0 rounded-full border-2 border-plum/10 border-t-peach" />
          <MemriesLogo className="h-9 w-9 text-plum" />
        </div>
        <h2 className="mt-8 font-display text-2xl font-semibold tracking-tight">
          {t('indexing.opening')}
        </h2>
      </div>
    </div>
  );
}
