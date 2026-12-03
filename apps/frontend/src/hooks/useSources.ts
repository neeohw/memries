import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  createSource,
  deleteSource,
  fetchMe,
  fetchSources,
  isUnauthorized,
  previewSource,
  scanSource,
  updateSource,
} from '../lib/api';
import type { SourceInput } from '../models/source';
import { indexQueryKey } from './useIndex';
import { uploadStatusQueryKey } from './useUploads';

export const meQueryKey = ['me'] as const;
export const sourcesQueryKey = ['admin', 'sources'] as const;

/**
 * Who the proxy says is asking (ADR 0032): a 401 here is what
 * tells App to show the sign-in form.
 *
 * Retrying an unauthorized response is pointless — the answer will not change
 * until a password is submitted — so only transport failures are retried.
 */
export function useMe() {
  return useQuery({
    queryKey: meQueryKey,
    queryFn: fetchMe,
    staleTime: Infinity,
    retry: (count, error) => !isUnauthorized(error) && count < 2,
  });
}

export function useSources(enabled: boolean) {
  return useQuery({ queryKey: sourcesQueryKey, queryFn: fetchSources, enabled });
}

/** Source changes queue an Index run on the server; refetch status so the library follows. */
function useSourceMutation<T>(mutationFn: (vars: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: sourcesQueryKey });
      void queryClient.invalidateQueries({ queryKey: indexQueryKey });
      // Saving a folder may have turned uploads on, off, or moved them.
      void queryClient.invalidateQueries({ queryKey: uploadStatusQueryKey });
    },
  });
}

export function useCreateSource() {
  return useSourceMutation((input: SourceInput) => createSource(input));
}

export function useUpdateSource() {
  return useSourceMutation(({ id, input }: { id: string; input: SourceInput }) =>
    updateSource(id, input),
  );
}

export function useDeleteSource() {
  return useSourceMutation((id: string) => deleteSource(id));
}

export function useScanSource() {
  return useSourceMutation((id: string) => scanSource(id));
}

/**
 * A dry run (ADR 0027). Deliberately not a useSourceMutation: it writes
 * nothing, so invalidating the source list and the index status would make
 * the app refetch over a request that changed neither. A mutation only
 * because it POSTs the unsaved form.
 */
export function usePreviewSource() {
  return useMutation({
    mutationFn: ({ id, input }: { id: string | null; input: SourceInput }) =>
      previewSource(id, input),
  });
}
