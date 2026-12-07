import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { deletePhotos, fetchTrash, purgePhoto, restorePhoto, setPhotoDate } from '../lib/api';
import { albumQueryKey } from './useAlbums';
import { photoQueryKey } from './usePhotos';
import { timelineHistogramQueryKey } from './useTimelineHistogram';
import { yearSummaryQueryKey } from './useYearSummary';

export const trashQueryKey = ['admin', 'trash'] as const;

/**
 * An admin's changes to files already in the library (ADR 0035). Each one
 * moves photos on the timeline or takes them off it, so every view of the
 * library is refetched, and the deleted items with them.
 */
function useLibraryMutation<T, R>(mutationFn: (vars: T) => Promise<R>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: () => {
      for (const queryKey of [
        photoQueryKey,
        timelineHistogramQueryKey,
        yearSummaryQueryKey,
        albumQueryKey,
        trashQueryKey,
      ]) {
        void queryClient.invalidateQueries({ queryKey });
      }
    },
  });
}

export function useTrash(enabled: boolean) {
  return useQuery({ queryKey: trashQueryKey, queryFn: fetchTrash, enabled });
}

export function useDeletePhotos() {
  return useLibraryMutation((ids: string[]) => deletePhotos(ids));
}

export function useSetPhotoDate() {
  return useLibraryMutation(({ id, local }: { id: string; local: string }) =>
    setPhotoDate(id, local),
  );
}

/** What a run over several deleted items came to. */
export interface EachResult {
  done: number;
  failed: { id: string; message: string }[];
}

/**
 * One request per item, in turn: the server restores or removes one file at a
 * time, and a restore indexes the photo again, which is not something to ask
 * of a single-board computer two hundred times at once. The library is
 * refetched once, at the end, rather than after every item.
 */
async function each(
  ids: string[],
  action: (id: string) => Promise<void>,
  onProgress?: (done: number) => void,
): Promise<EachResult> {
  const result: EachResult = { done: 0, failed: [] };
  for (const id of ids) {
    try {
      await action(id);
    } catch (err) {
      result.failed.push({ id, message: err instanceof Error ? err.message : String(err) });
    }
    result.done += 1;
    onProgress?.(result.done);
  }
  return result;
}

type Batch = { ids: string[]; onProgress?: (done: number) => void };

export function useRestorePhotos() {
  return useLibraryMutation(({ ids, onProgress }: Batch) => each(ids, restorePhoto, onProgress));
}

export function usePurgePhotos() {
  return useLibraryMutation(({ ids, onProgress }: Batch) => each(ids, purgePhoto, onProgress));
}
