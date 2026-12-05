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

export function useRestorePhoto() {
  return useLibraryMutation((id: string) => restorePhoto(id));
}

export function usePurgePhoto() {
  return useLibraryMutation((id: string) => purgePhoto(id));
}
