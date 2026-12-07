import { useCallback, useMemo, useState } from 'react';
import type { MediaKind } from './lib/selection';
import { AlbumPage } from './components/AlbumPage';
import { AccountView } from './components/AccountView';
import { AlbumsView } from './components/AlbumsView';
import { AppShell } from './components/AppShell';
import { UploadProvider } from './hooks/useUploads';
import { FavoritesView } from './components/FavoritesView';
import { IndexingScreen } from './components/IndexingScreen';
import { PhotoActionsMenu } from './components/PhotoActionsMenu';
import { PhotoViewer } from './components/PhotoViewer';
import { enterFullscreen, exitFullscreen, wantsFullscreenViewer } from './lib/fullscreen';
import { SourcesView } from './components/SourcesView';
import { ConfirmDeleteDialog, DateDialog } from './components/EditDialogs';
import { TrashCard, TrashPage } from './components/TrashView';
import {
  useDeletePhotos,
  usePurgePhotos,
  useRestorePhotos,
  useSetPhotoDate,
  useTrash,
} from './hooks/useEdits';
import { Timeline } from './components/Timeline';
import {
  useAddPhotoToAlbum,
  useAddPhotosToAlbum,
  useAlbums,
  useCreateAlbum,
  useDeleteAlbums,
  useRemovePhotoFromAlbum,
} from './hooks/useAlbums';
import { useIndex } from './hooks/useIndex';
import { useIndexFailures } from './hooks/useIndexFailures';
import { useStoredZoom } from './hooks/useStoredZoom';
import { useTimelineHistogram } from './hooks/useTimelineHistogram';
import { useYearSummary } from './hooks/useYearSummary';
import {
  useCreateSource,
  useDeleteSource,
  useMe,
  usePreviewSource,
  useScanSource,
  useSources,
  useUpdateSource,
} from './hooks/useSources';
import { I18nProvider, useT } from './i18n/I18nProvider';
import { useLocale } from './hooks/useLocale';
import { isUnauthorized } from './lib/api';
import { yearCeiling } from './lib/takenAt';
import { resolveViewerList, type ViewerState } from './lib/viewerList';
import { flattenPhotos, useBatchFavorite, usePhotos, useToggleFavorite } from './hooks/usePhotos';
import type { Granularity, NavTab, Photo } from './models/photo';

/**
 * There is no sign-in here. A forward-auth proxy authenticates before this
 * app is ever served, and `/api/me` reports who it said is asking (ADR 0032).
 *
 * So a 401 is not a reader who needs to log in — they already did, or they
 * could not have got this far. It means the proxy is not passing identity to
 * the server, which is a deployment to fix rather than a form to fill in.
 */
export default function App() {
  const me = useMe();
  // Resolved before `/api/me` answers, so the error screens are already in
  // the reader's browser language (ADR 0021).
  const { locale } = useLocale(me.data);

  return (
    <I18nProvider locale={locale}>
      <AppRoutes me={me} />
    </I18nProvider>
  );
}

function AppRoutes({ me }: { me: ReturnType<typeof useMe> }) {
  const t = useT();

  if (me.isPending) {
    return (
      <div className="grid min-h-dvh place-items-center bg-cream" role="status">
        <span className="sr-only">{t('app.loading')}</span>
        <span
          className="h-10 w-10 animate-pulse rounded-full bg-gradient-to-br from-peach to-blush"
          aria-hidden
        />
      </div>
    );
  }

  if (me.isError) {
    const noIdentity = isUnauthorized(me.error);
    return (
      <div
        className="flex min-h-dvh flex-col items-center justify-center bg-cream px-6 text-center text-plum"
        role="alert"
      >
        <p className="font-display text-2xl font-semibold tracking-tight">
          {noIdentity ? t('app.noIdentityTitle') : t('app.unreachableTitle')}
        </p>
        <p className="mt-2 max-w-xs text-sm text-ink">
          {noIdentity ? t('app.noIdentityBody') : t('app.unreachableBody')}
        </p>
        <button
          type="button"
          onClick={() => void me.refetch()}
          className="mt-5 min-h-11 rounded-full bg-plum px-5 text-sm font-medium text-cream"
        >
          {t('app.retry')}
        </button>
      </div>
    );
  }

  return <Library />;
}

function Library() {
  const {
    status: indexStatus,
    stop: indexStop,
    stopping: indexStopping,
    canStop: indexCanStop,
  } = useIndex();
  const [tab, setTab] = useState<NavTab>('memories');
  const [granularity, setGranularity] = useStoredZoom();
  /**
   * The feed's exclusive upper bound on capture time, or null for the whole
   * library, with the photo to land on inside it.
   *
   * Both are set by drilling out of year view and cleared by zooming back in.
   * The bound is the start of the year *after* whatever was clicked, so the
   * whole of that year is above the reader and can be scrolled back up
   * through; the anchor is what the timeline pages down to. The feed still
   * pages newest-first and still runs off the bottom into older photos — only
   * where it starts moved, which is what makes opening 2019 a handful of
   * requests instead of twenty pages of them (ADR 0031).
   */
  const [focusTo, setFocusTo] = useState<string | null>(null);
  const [focusAnchor, setFocusAnchor] = useState<string | undefined>(undefined);
  const [lastFocus, setLastFocus] = useState<HTMLElement | null>(null);
  const [viewer, setViewer] = useState<(ViewerState & { origin: DOMRect | null }) | null>(null);
  const [actionsPhoto, setActionsPhoto] = useState<Photo | null>(null);
  const [selectedAlbumId, setSelectedAlbumId] = useState<string | null>(null);
  const [indexVisible, setIndexVisible] = useState(true);
  // Only once an admin opens the list on the Folders page: the count is in the
  // status already, and this names paths on the server's disk (ADR 0023).
  const [showScanFailures, setShowScanFailures] = useState(false);

  // Year view reads a sampled overview of the whole library instead of the
  // feed: a few photos per month per year, with each year's real count (ADR
  // 0031). Enabled only at that level, so a reader who never zooms out never
  // pays for it.
  const yearMode = granularity === 'year';
  const summaryQuery = useYearSummary(yearMode);
  const feedFilter = useMemo(() => (focusTo ? { to: focusTo } : undefined), [focusTo]);
  const timelineQuery = usePhotos(true, feedFilter);
  // Drives the date scrubber's track. Independent of which tab is open so the
  // scrubber is ready the moment Memories is.
  const histogramQuery = useTimelineHistogram(true);
  const favoritesQuery = usePhotos(tab === 'favorites', { favorite: true });

  const meQuery = useMe();
  const admin = meQuery.data?.admin === true;
  const {
    stored: storedLocale,
    setLocale: changeLocale,
    saving: savingLocale,
  } = useLocale(meQuery.data);
  const sourcesQuery = useSources(admin && tab === 'folders');
  const scanFailures = useIndexFailures(admin && tab === 'folders' && showScanFailures);
  const createSourceMutation = useCreateSource();
  const updateSourceMutation = useUpdateSource();
  const deleteSourceMutation = useDeleteSource();
  const scanSourceMutation = useScanSource();
  const previewSourceMutation = usePreviewSource();

  const albumsQuery = useAlbums();
  const favoriteMutation = useToggleFavorite();
  const createAlbumMutation = useCreateAlbum();
  const deleteAlbumsMutation = useDeleteAlbums();
  const addPhotoMutation = useAddPhotoToAlbum();
  const removePhotoMutation = useRemovePhotoFromAlbum();
  const batchFavoriteMutation = useBatchFavorite();
  const addPhotosMutation = useAddPhotosToAlbum();

  // An admin's changes to the files themselves (ADR 0035): each asks first,
  // in a dialog over whatever is open.
  const t = useT();
  const trashQuery = useTrash(admin && tab === 'folders');
  const deleteMutation = useDeletePhotos();
  const dateMutation = useSetPhotoDate();
  const restoreMutation = useRestorePhotos();
  const purgeMutation = usePurgePhotos();
  const [trashOpen, setTrashOpen] = useState(false);
  const [deleting, setDeleting] = useState<{
    ids: string[];
    kind: MediaKind;
    done: () => void;
  } | null>(null);
  const [dating, setDating] = useState<Photo | null>(null);
  const [editError, setEditError] = useState<string | undefined>(undefined);
  const errorText = (err: unknown) => (err instanceof Error ? err.message : String(err));
  const confirmDelete = async () => {
    if (!deleting) return;
    setEditError(undefined);
    try {
      const result = await deleteMutation.mutateAsync(deleting.ids);
      if (result.refused.length > 0) {
        setEditError(t('edit.refused', { count: result.refused.length }));
        return;
      }
      deleting.done();
      setDeleting(null);
    } catch (err) {
      setEditError(errorText(err));
    }
  };
  const saveDate = async (local: string) => {
    if (!dating) return;
    setEditError(undefined);
    try {
      await dateMutation.mutateAsync({ id: dating.id, local });
      setDating(null);
    } catch (err) {
      setEditError(errorText(err));
    }
  };

  const activeQuery = tab === 'favorites' ? favoritesQuery : timelineQuery;
  const showQueryError = activeQuery.isError && tab !== 'folders';

  // The curtain lifts when the library's first page has landed, one way or
  // the other. It no longer waits on an index run: a reader is not kept out
  // because an admin is scanning, and there is no state it can be stuck in
  // (ADR 0004).
  const canLeaveIndex = activeQuery.isSuccess || activeQuery.isError;
  const hideIndex = useCallback(() => setIndexVisible(false), []);

  /**
   * Changes the zoom level and, leaving year view, starts the feed at whatever
   * was clicked there.
   *
   * Only on the way out of year view. Zooming between month and week keeps
   * whatever bound is in force: re-deriving it from the group on screen would
   * change the query key — and so refetch the feed — every time a reader
   * scrolled into the previous year and then zoomed (ADR 0031).
   */
  const changeGranularity = useCallback(
    (next: Granularity, anchorTakenAt?: string) => {
      if (next === 'year') {
        setFocusTo(null);
        setFocusAnchor(undefined);
      } else if (granularity === 'year' && anchorTakenAt) {
        setFocusTo(yearCeiling(anchorTakenAt) || null);
        setFocusAnchor(anchorTakenAt);
      }
      setGranularity(next);
    },
    [granularity, setGranularity],
  );

  // The summary, when year view has one. A failed summary request falls back
  // to the feed rather than to an empty screen: the old behaviour is still a
  // timeline, only a shorter one.
  const summary = yearMode ? summaryQuery.data : undefined;
  const summaryPhotos = useMemo(() => (summary ?? []).flatMap((year) => year.photos), [summary]);
  const yearTotals = useMemo(
    () =>
      summary ? Object.fromEntries(summary.map((year) => [year.year, year.count])) : undefined,
    [summary],
  );
  const feedPhotos = flattenPhotos(timelineQuery.data);
  const timelinePhotos = summary ? summaryPhotos : feedPhotos;
  const favoritesPhotos = flattenPhotos(favoritesQuery.data);
  const albums = albumsQuery.data ?? [];

  const tabPhotos = tab === 'favorites' ? favoritesPhotos : timelinePhotos;

  const liveViewerList = viewer ? resolveViewerList(viewer, tabPhotos) : [];

  const liveActionsPhoto = actionsPhoto
    ? (tabPhotos.find((photo) => photo.id === actionsPhoto.id) ?? actionsPhoto)
    : null;

  const openPhoto = (photo: Photo, origin: HTMLElement, list: Photo[]) => {
    setLastFocus(origin);
    // Here and nowhere else: the browser grants fullscreen only from a user
    // gesture, and this runs inside the tap that opened the photo. Reacting to
    // a rotation instead would be refused, which is why the address bar cannot
    // simply be made to go away on turning the phone.
    if (wantsFullscreenViewer()) enterFullscreen();
    // Opening a photo from year view also zooms the timeline to the week
    // around it, so the list to arrow through is the feed that change is
    // fetching rather than the year sample that was clicked (ADR 0031).
    const follow = tab === 'memories' && yearMode;
    setViewer({
      id: photo.id,
      origin: origin.getBoundingClientRect(),
      list: follow ? [photo] : list,
      follow,
    });
  };

  const closeViewer = () => {
    exitFullscreen();
    setViewer(null);
    lastFocus?.focus();
  };

  const openActions = (photo: Photo, origin: HTMLElement) => {
    setLastFocus(origin);
    setActionsPhoto(photo);
  };

  const closeActions = () => {
    setActionsPhoto(null);
    lastFocus?.focus();
  };

  const toggleFavorite = (id: string, favorite: boolean) => {
    favoriteMutation.mutate({ id, favorite });
  };

  const addToAlbum = (albumId: string, photoId: string) => {
    addPhotoMutation.mutate({ albumId, photoId });
  };

  const changeTab = (next: NavTab) => {
    if (next === tab && next === 'albums') {
      setSelectedAlbumId(null);
      return;
    }
    setTab(next);
    if (next !== 'albums') setSelectedAlbumId(null);
    setTrashOpen(false);
  };

  const showGallery = !indexVisible || canLeaveIndex;

  return (
    <UploadProvider>
      {showGallery && (
        <AppShell tab={tab} onTabChange={changeTab} admin={admin}>
          {showQueryError && (
            <div
              className="flex flex-1 flex-col items-center justify-center px-6 text-center"
              role="alert"
            >
              <p className="font-display text-2xl font-semibold tracking-tight">
                We could not load your photos
              </p>
              <p className="mt-2 max-w-xs text-sm text-ink">
                Something went quietly wrong. You can try again in a moment.
              </p>
              <button
                type="button"
                onClick={() => void activeQuery.refetch()}
                className="mt-5 min-h-11 rounded-full bg-plum px-5 text-sm font-medium text-cream"
              >
                Try again
              </button>
            </div>
          )}
          {timelineQuery.isSuccess && tab === 'memories' && (
            <Timeline
              photos={timelinePhotos}
              granularity={granularity}
              onGranularityChange={changeGranularity}
              anchorTakenAt={focusAnchor}
              groupTotals={yearTotals}
              onOpen={openPhoto}
              onActions={openActions}
              hasNextPage={summary ? false : timelineQuery.hasNextPage}
              isFetchingNextPage={summary ? false : timelineQuery.isFetchingNextPage}
              fetchNextPage={() => {
                if (summary) return;
                void timelineQuery.fetchNextPage();
              }}
              fetchError={summary ? false : timelineQuery.isFetchNextPageError}
              noFolders={indexStatus?.sources === 0}
              onAddFolder={admin ? () => changeTab('folders') : undefined}
              histogram={histogramQuery.data}
              albums={albums}
              onSelectionFavorite={(ids, favorite) =>
                batchFavoriteMutation.mutate({ ids, favorite })
              }
              onSelectionCreateAlbum={(ids, name) =>
                createAlbumMutation.mutate({ name, photoIds: ids })
              }
              onSelectionAddToAlbum={(ids, albumId) =>
                addPhotosMutation.mutate({ albumId, photoIds: ids })
              }
              onSelectionDelete={
                admin ? (ids, clear, kind) => setDeleting({ ids, kind, done: clear }) : undefined
              }
            />
          )}
          {tab === 'account' && (
            <AccountView
              email={meQuery.data?.email ?? ''}
              locale={storedLocale}
              onLocaleChange={changeLocale}
              logoutUrl={meQuery.data?.logoutUrl}
              saving={savingLocale}
            />
          )}
          {tab === 'folders' && admin && !trashOpen && (
            <SourcesView
              sources={sourcesQuery.data?.sources ?? []}
              roots={sourcesQuery.data?.roots ?? []}
              loading={sourcesQuery.isLoading}
              loadError={sourcesQuery.isError}
              onCreate={(input) => createSourceMutation.mutateAsync(input)}
              onUpdate={(id, input) => updateSourceMutation.mutateAsync({ id, input })}
              onDelete={(id) => deleteSourceMutation.mutateAsync(id)}
              onScan={(id) => scanSourceMutation.mutateAsync(id)}
              onPreview={(id, input) => previewSourceMutation.mutateAsync({ id, input })}
              indexStatus={indexStatus}
              // A scan is minutes of a single-board computer, so whoever
              // started it can call it off — from the page that shows it
              // running. Only while one is in flight (ADR 0004).
              onStopScan={indexCanStop ? indexStop : undefined}
              stoppingScan={indexStopping}
              scanFailures={scanFailures.data}
              scanFailuresLoading={scanFailures.isPending && showScanFailures}
              scanFailuresError={scanFailures.isError}
              onShowScanFailures={setShowScanFailures}
              footer={
                <section aria-labelledby="trash-heading" className="mt-8">
                  <h2
                    id="trash-heading"
                    className="mb-3 font-display text-lg font-semibold tracking-tight text-plum"
                  >
                    {t('trash.heading')}
                  </h2>
                  <ul className="grid list-none grid-cols-2 gap-3 p-0 min-[800px]:grid-cols-3 min-[1280px]:grid-cols-4 min-[1600px]:grid-cols-5 min-[2000px]:grid-cols-6">
                    <li>
                      <TrashCard
                        items={trashQuery.data ?? []}
                        loading={trashQuery.isLoading}
                        onOpen={() => setTrashOpen(true)}
                      />
                    </li>
                  </ul>
                </section>
              }
            />
          )}
          {tab === 'folders' && admin && trashOpen && (
            <TrashPage
              items={trashQuery.data ?? []}
              loading={trashQuery.isLoading}
              loadError={trashQuery.isError}
              onBack={() => setTrashOpen(false)}
              onRestore={(batch) => restoreMutation.mutateAsync(batch)}
              onPurge={(batch) => purgeMutation.mutateAsync(batch)}
            />
          )}
          {tab === 'albums' && selectedAlbumId && (
            <AlbumPage
              albumId={selectedAlbumId}
              onBack={() => setSelectedAlbumId(null)}
              onOpen={openPhoto}
              onActions={openActions}
            />
          )}
          {tab === 'albums' && !selectedAlbumId && (
            <AlbumsView
              albums={albums}
              onCreate={(name) => createAlbumMutation.mutate({ name })}
              onDelete={(ids) => deleteAlbumsMutation.mutate(ids)}
              onOpen={(album) => setSelectedAlbumId(album.id)}
              creating={createAlbumMutation.isPending}
            />
          )}
          {favoritesQuery.isSuccess && tab === 'favorites' && (
            <FavoritesView photos={favoritesPhotos} onOpen={openPhoto} onActions={openActions} />
          )}

          {viewer && liveViewerList.length > 0 && (
            <PhotoViewer
              photos={liveViewerList}
              activeId={viewer.id}
              origin={viewer.origin}
              onClose={closeViewer}
              onChange={(id) => setViewer({ ...viewer, id })}
              onToggleFavorite={toggleFavorite}
              albums={albums}
              onAddToAlbum={addToAlbum}
              // Only inside an Album, where the set is finite and somebody
              // chose both what is in it and the order.
              showPosition={tab === 'albums' && selectedAlbumId !== null}
              onEditDate={admin ? (photo) => setDating(photo) : undefined}
              onDelete={
                admin
                  ? (photo) => setDeleting({ ids: [photo.id], kind: photo.kind, done: closeViewer })
                  : undefined
              }
            />
          )}

          {deleting && (
            <ConfirmDeleteDialog
              count={deleting.ids.length}
              kind={deleting.kind}
              days={60}
              busy={deleteMutation.isPending}
              error={editError}
              onConfirm={() => void confirmDelete()}
              onCancel={() => {
                setDeleting(null);
                setEditError(undefined);
              }}
            />
          )}
          {dating && (
            <DateDialog
              takenAt={dating.takenAt}
              busy={dateMutation.isPending}
              error={editError}
              onSave={(local) => void saveDate(local)}
              onCancel={() => {
                setDating(null);
                setEditError(undefined);
              }}
            />
          )}

          {liveActionsPhoto && !viewer && (
            <>
              <div
                className="fixed inset-0 z-[55] bg-black/40"
                aria-hidden
                onClick={closeActions}
              />
              <PhotoActionsMenu
                photo={liveActionsPhoto}
                albums={albums}
                mode={selectedAlbumId ? 'album' : 'library'}
                onClose={closeActions}
                onToggleFavorite={toggleFavorite}
                onAddToAlbum={addToAlbum}
                onRemoveFromAlbum={
                  selectedAlbumId
                    ? () =>
                        removePhotoMutation.mutate({
                          albumId: selectedAlbumId,
                          photoId: liveActionsPhoto.id,
                        })
                    : undefined
                }
              />
            </>
          )}
        </AppShell>
      )}
      {indexVisible && <IndexingScreen leaving={canLeaveIndex} onExited={hideIndex} />}
    </UploadProvider>
  );
}
