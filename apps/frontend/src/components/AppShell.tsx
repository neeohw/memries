import type { ReactNode } from 'react';
import type { NavTab } from '../models/photo';
import { BottomNavigation, NavButtons } from './BottomNavigation';
import { AccountButton } from './AccountButton';
import { SettingsButton } from './SettingsButton';
import { ThemeToggle } from './ThemeToggle';
import { MemriesLogo } from './Logo';
import { TopHeader } from './TopHeader';
import { useI18n } from '../i18n/I18nProvider';

export function AppShell({
  tab,
  onTabChange,
  admin = false,
  children,
}: {
  tab: NavTab;
  onTabChange: (tab: NavTab) => void;
  admin?: boolean;
  children: ReactNode;
}) {
  const { t } = useI18n();
  return (
    <div className="relative flex h-dvh overflow-hidden bg-cream text-plum">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-[70] focus:rounded-full focus:bg-plum focus:px-4 focus:py-2 focus:text-sm focus:font-medium focus:text-cream"
      >
        Skip to content
      </a>

      <aside
        data-nav-layout="side"
        className="relative z-30 hidden w-16 shrink-0 flex-col items-center justify-between border-r border-plum/5 py-4 min-[800px]:flex"
      >
        <div className="flex w-full flex-col items-center gap-6">
          {/* No chip behind it: the mark is already a frame, and a rounded
              square inside a rounded square reads as two frames. It carries
              its own name here, because the rail shows no text. */}
          <MemriesLogo title="Memries" className="h-9 w-9 shrink-0" />
          <nav aria-label={t('nav.main')} className="w-full">
            <NavButtons tab={tab} onChange={onTabChange} orientation="vertical" />
          </nav>
        </div>
        <div className="flex w-full flex-col items-center">
          <ThemeToggle />
          {admin && (
            <SettingsButton selected={tab === 'folders'} onOpen={() => onTabChange('folders')} />
          )}
          <AccountButton selected={tab === 'account'} onOpen={() => onTabChange('account')} />
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <TopHeader
          tab={tab}
          admin={admin}
          onOpenAccount={() => onTabChange('account')}
          onOpenSettings={() => onTabChange('folders')}
        />
        <main id="main-content" tabIndex={-1} className="flex min-h-0 flex-1 flex-col outline-none">
          {children}
        </main>
        <BottomNavigation tab={tab} onChange={onTabChange} />
      </div>
    </div>
  );
}
