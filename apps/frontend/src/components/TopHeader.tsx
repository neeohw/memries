import type { NavTab } from '../models/photo';
import { AccountButton } from './AccountButton';
import { MemriesLogo } from './Logo';
import { SettingsButton } from './SettingsButton';
import { ThemeToggle } from './ThemeToggle';
import { UploadButton } from './UploadButton';

export function TopHeader({
  tab,
  admin = false,
  onOpenAccount,
  onOpenSettings,
}: {
  tab: NavTab;
  admin?: boolean;
  onOpenAccount?: () => void;
  onOpenSettings?: () => void;
}) {
  return (
    <header className="flex items-center justify-between gap-3 px-3 py-1.5 min-[800px]:hidden">
      <div className="flex items-center gap-2">
        {/* Unnamed on purpose: the name is spelt out beside it, so a title
            here would have a screen reader say "Memries" twice. */}
        <MemriesLogo className="h-6 w-6 shrink-0 text-plum" />
        <p className="font-display text-lg font-semibold tracking-tight text-plum">Memries</p>
      </div>
      <div className="flex items-center">
        <UploadButton />
        <ThemeToggle />
        {admin && onOpenSettings && (
          <SettingsButton selected={tab === 'folders'} onOpen={onOpenSettings} />
        )}
        {onOpenAccount && <AccountButton selected={tab === 'account'} onOpen={onOpenAccount} />}
      </div>
    </header>
  );
}
