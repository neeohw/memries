import { createContext, useCallback, useContext, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch } from '../lib/api';
import {
  isUploadable,
  newSessionId,
  runLimited,
  sendFile,
  UPLOAD_CONCURRENCY,
  type UploadErrorKey,
} from '../lib/upload';
import { albumQueryKey } from './useAlbums';
import { photoQueryKey } from './usePhotos';
import { timelineHistogramQueryKey } from './useTimelineHistogram';
import { yearSummaryQueryKey } from './useYearSummary';

export const uploadStatusQueryKey = ['upload', 'status'] as const;

export type UploadState = 'queued' | 'uploading' | 'indexing' | 'added' | 'duplicate' | 'failed';

export type UploadItem = {
  id: number;
  name: string;
  state: UploadState;
  /** Share of the bytes sent, 0..1. */
  progress: number;
  error?: UploadErrorKey;
};

type Uploads = {
  /** Whether a Folder accepts uploads; the button is hidden until it does. */
  enabled: boolean;
  items: UploadItem[];
  /** True while any file of any batch is still on its way. */
  busy: boolean;
  add: (files: Iterable<File>) => void;
  /** Forgets finished files; the ones still going stay. */
  clear: () => void;
};

const UploadContext = createContext<Uploads | null>(null);

async function fetchUploadEnabled(): Promise<boolean> {
  const res = await apiFetch('/api/upload');
  const body = (await res.json()) as { enabled?: boolean };
  return body.enabled === true;
}

const finished = (state: UploadState) =>
  state === 'added' || state === 'duplicate' || state === 'failed';

export function UploadProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: uploadStatusQueryKey,
    queryFn: fetchUploadEnabled,
    staleTime: 60_000,
  });
  const [items, setItems] = useState<UploadItem[]>([]);
  const nextId = useRef(1);

  const patch = useCallback((id: number, change: Partial<UploadItem>) => {
    setItems((current) => current.map((item) => (item.id === id ? { ...item, ...change } : item)));
  }, []);

  const add = useCallback(
    (files: Iterable<File>) => {
      const batch = Array.from(files).map((file) => ({ file, id: nextId.current++ }));
      if (batch.length === 0) return;
      setItems((current) => [
        ...current,
        ...batch.map(({ file, id }) =>
          isUploadable(file.name)
            ? { id, name: file.name, state: 'queued' as const, progress: 0 }
            : {
                id,
                name: file.name,
                state: 'failed' as const,
                progress: 0,
                error: 'unsupported' as const,
              },
        ),
      ]);
      const session = newSessionId();
      const sendable = batch.filter(({ file }) => isUploadable(file.name));
      void runLimited(sendable, UPLOAD_CONCURRENCY, async ({ file, id }) => {
        patch(id, { state: 'uploading' });
        const outcome = await sendFile(
          file,
          session,
          (progress) => patch(id, { progress }),
          () => patch(id, { state: 'indexing', progress: 1 }),
        );
        if (outcome.kind === 'failed') {
          patch(id, { state: 'failed', error: outcome.error });
          if (outcome.error === 'off') {
            void queryClient.invalidateQueries({ queryKey: uploadStatusQueryKey });
          }
        } else {
          patch(id, { state: outcome.kind, progress: 1 });
        }
      }).then(() => {
        // Once per batch, not per file: each refetch of the feed is pages of
        // five hundred photos, and the reader is looking at the panel anyway.
        void queryClient.invalidateQueries({ queryKey: photoQueryKey });
        void queryClient.invalidateQueries({ queryKey: timelineHistogramQueryKey });
        void queryClient.invalidateQueries({ queryKey: yearSummaryQueryKey });
        void queryClient.invalidateQueries({ queryKey: albumQueryKey });
      });
    },
    [patch, queryClient],
  );

  const clear = useCallback(() => {
    setItems((current) => current.filter((item) => !finished(item.state)));
  }, []);

  const value = useMemo<Uploads>(
    () => ({
      enabled: status.data === true,
      items,
      busy: items.some((item) => !finished(item.state)),
      add,
      clear,
    }),
    [status.data, items, add, clear],
  );
  return <UploadContext.Provider value={value}>{children}</UploadContext.Provider>;
}

/** Upload state, or a disabled stand-in outside the provider (tests, sign-in). */
export function useUploads(): Uploads {
  return (
    useContext(UploadContext) ?? {
      enabled: false,
      items: [],
      busy: false,
      add: () => undefined,
      clear: () => undefined,
    }
  );
}
