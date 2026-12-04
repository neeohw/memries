import { createContext, useCallback, useContext, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiFetch } from '../lib/api';
import {
  isUploadable,
  newSessionId,
  runLimited,
  uploadResumable,
  UPLOAD_CONCURRENCY,
  xhrTransport,
  type UploadErrorKey,
} from '../lib/upload';
import {
  findSaved,
  forgetUpload,
  loadSaved,
  saveUpload,
  type SavedUpload,
} from '../lib/uploadStore';
import { albumQueryKey } from './useAlbums';
import { photoQueryKey } from './usePhotos';
import { timelineHistogramQueryKey } from './useTimelineHistogram';
import { yearSummaryQueryKey } from './useYearSummary';

export const uploadStatusQueryKey = ['upload', 'status'] as const;

export type UploadState =
  | 'queued'
  | 'uploading'
  /** No answer: waiting for the connection, or for the tab to come back. */
  | 'paused'
  | 'indexing'
  | 'added'
  | 'duplicate'
  | 'failed'
  /** Begun on an earlier visit and cut off; picking the file again resumes it. */
  | 'interrupted';

export type UploadItem = {
  id: number;
  name: string;
  state: UploadState;
  /** Share of the file the server holds, 0..1. */
  progress: number;
  error?: UploadErrorKey;
  /** For an interrupted row: what the server knows it by. */
  saved?: SavedUpload;
};

type Uploads = {
  /** Whether a Folder accepts uploads; the button is hidden until it does. */
  enabled: boolean;
  items: UploadItem[];
  /** True while any file is still on its way. */
  busy: boolean;
  add: (files: Iterable<File>) => void;
  /** Stops one file: an upload in flight is cancelled on the server too, an
   * interrupted one is forgotten. */
  cancel: (id: number) => void;
  /** Forgets finished files; the ones still going, or interrupted, stay. */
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

const active = (state: UploadState) =>
  state === 'queued' || state === 'uploading' || state === 'paused' || state === 'indexing';

export function UploadProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: uploadStatusQueryKey,
    queryFn: fetchUploadEnabled,
    staleTime: 60_000,
  });
  const nextId = useRef(1);
  const controllers = useRef(new Map<number, AbortController>());
  // What an earlier visit left half-sent. Negative ids, so they never meet
  // the ones counted up for files added in this one.
  const [items, setItems] = useState<UploadItem[]>(() =>
    loadSaved().map((saved, n) => ({
      id: -(n + 1),
      name: saved.name,
      state: 'interrupted' as const,
      progress: 0,
      saved,
    })),
  );

  const patch = useCallback((id: number, change: Partial<UploadItem>) => {
    setItems((current) => current.map((item) => (item.id === id ? { ...item, ...change } : item)));
  }, []);

  const add = useCallback(
    (files: Iterable<File>) => {
      const waiting = items.filter((item) => item.state === 'interrupted' && item.saved);
      const saved = waiting.map((item) => item.saved as SavedUpload);
      const freshSession = newSessionId();
      const batch = Array.from(files).map((file) => {
        const resume = isUploadable(file.name) ? findSaved(file, saved) : undefined;
        // A resumed file takes the place of its interrupted row.
        const row = resume && waiting.find((item) => item.saved?.id === resume.id);
        const id = row ? row.id : nextId.current++;
        return { file, id, resume, session: resume?.session ?? freshSession };
      });
      if (batch.length === 0) return;

      setItems((current) => {
        const resumed = new Set(batch.filter((b) => b.resume).map((b) => b.id));
        const kept = current.filter((item) => !resumed.has(item.id));
        return [
          ...kept,
          ...batch.map(({ file, id }) =>
            isUploadable(file.name)
              ? { id, name: file.name, state: 'queued' as const, progress: 0, saved: undefined }
              : {
                  id,
                  name: file.name,
                  state: 'failed' as const,
                  progress: 0,
                  error: 'unsupported' as const,
                },
          ),
        ];
      });

      const sendable = batch.filter(({ file }) => isUploadable(file.name));
      void runLimited(sendable, UPLOAD_CONCURRENCY, async ({ file, id, resume, session }) => {
        const controller = new AbortController();
        controllers.current.set(id, controller);
        let uploadId = resume?.id;
        patch(id, { state: 'uploading' });
        const outcome = await uploadResumable(file, session, {
          resumeId: resume?.id,
          signal: controller.signal,
          onBegin: (begun) => {
            uploadId = begun;
            saveUpload({
              id: begun,
              session,
              name: file.name,
              size: file.size,
              lastModified: file.lastModified,
            });
          },
          onProgress: (progress) => patch(id, { progress }),
          onPaused: (paused) => patch(id, { state: paused ? 'paused' : 'uploading' }),
          onSent: () => patch(id, { state: 'indexing', progress: 1 }),
        });
        controllers.current.delete(id);
        if (uploadId) forgetUpload(uploadId);
        if (resume) forgetUpload(resume.id);
        switch (outcome.kind) {
          case 'cancelled':
            setItems((current) => current.filter((item) => item.id !== id));
            break;
          case 'failed':
            patch(id, { state: 'failed', error: outcome.error });
            if (outcome.error === 'off') {
              void queryClient.invalidateQueries({ queryKey: uploadStatusQueryKey });
            }
            break;
          default:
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
    [items, patch, queryClient],
  );

  const cancel = useCallback(
    (id: number) => {
      const controller = controllers.current.get(id);
      if (controller) {
        // The upload loop cancels it on the server and removes the row.
        controller.abort();
        return;
      }
      const saved = items.find((item) => item.id === id)?.saved;
      if (saved) {
        forgetUpload(saved.id);
        void xhrTransport.cancel(saved.id);
      }
      setItems((current) => current.filter((item) => item.id !== id));
    },
    [items],
  );

  const clear = useCallback(() => {
    setItems((current) => current.filter((item) => !finished(item.state)));
  }, []);

  const value = useMemo<Uploads>(
    () => ({
      enabled: status.data === true,
      items,
      busy: items.some((item) => active(item.state)),
      add,
      cancel,
      clear,
    }),
    [status.data, items, add, cancel, clear],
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
      cancel: () => undefined,
      clear: () => undefined,
    }
  );
}
