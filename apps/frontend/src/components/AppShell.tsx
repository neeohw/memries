import { useRef, useState } from 'react';
import type { DragEvent, ReactNode } from 'react';
import type { NavTab } from '../models/photo';
import { BottomNavigation, NavButtons } from './BottomNavigation';
import { AccountButton } from './AccountButton';
import { SettingsButton } from './SettingsButton';
import { ThemeToggle } from './ThemeToggle';
import { MemriesLogo } from './Logo';
import { TopHeader } from './TopHeader';
import { UploadButton } from './UploadButton';
import { UploadPanel } from './UploadPanel';
import { UploadIcon } from './icons';
import { useI18n } from '../i18n/I18nProvider';
import { useUploads } from '../hooks/useUploads';

/** Whether a drag carries files, as opposed to text or a link. */
function carriesFiles(event: DragEvent): boolean {
  return Array.from(event.dataTransfer?.types ?? []).includes('Files');
}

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
  const uploads = useUploads();
  const [dropping, setDropping] = useState(false);
  // dragenter and dragleave fire for every child crossed, so the overlay
  // follows a count rather than the last event.
  const depth = useRef(0);
  const dropProps = uploads.enabled
    ? {
        onDragEnter: (event: DragEvent) => {
          if (!carriesFiles(event)) return;
          event.preventDefault();
          depth.current += 1;
          setDropping(true);
        },
        onDragOver: (event: DragEvent) => {
          if (!carriesFiles(event)) return;
          event.preventDefault();
          event.dataTransfer.dropEffect = 'copy';
        },
        onDragLeave: (event: DragEvent) => {
          if (!carriesFiles(event)) return;
          depth.current = Math.max(0, depth.current - 1);
          if (depth.current === 0) setDropping(false);
        },
        onDrop: (event: DragEvent) => {
          if (!carriesFiles(event)) return;
          event.preventDefault();
          depth.current = 0;
          setDropping(false);
          uploads.add(event.dataTransfer.files);
        },
      }
    : {};
  return (
    <div className="relative flex h-dvh overflow-hidden bg-cream text-plum" {...dropProps}>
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
          <UploadButton />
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
      <UploadPanel />
      {dropping && (
        <div
          className="pointer-events-none absolute inset-0 z-[60] grid place-items-center bg-cream/80 p-6"
          data-testid="upload-drop-overlay"
        >
          <div className="flex flex-col items-center gap-3 rounded-2xl border-2 border-dashed border-plum/40 px-10 py-8 text-center">
            <UploadIcon className="h-8 w-8" />
            <p className="font-medium">{t('upload.dropHint')}</p>
          </div>
        </div>
      )}
    </div>
  );
}
