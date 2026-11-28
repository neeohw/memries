import { useQuery } from '@tanstack/react-query';
import { fetchIndexFailures, isUnauthorized } from '../lib/api';

export const indexFailuresQueryKey = ['index', 'failures'] as const;

/**
 * What the last Index run could not read (ADR 0023).
 *
 * Fetched only once asked for, not alongside the status: the count is on the
 * Folders page already, and the list behind it is a handful of rows nobody
 * needs until they want to know which files. A reader who is not an admin
 * gets a 403 and no retries, because that answer will not change.
 */
export function useIndexFailures(enabled: boolean) {
  return useQuery({
    queryKey: indexFailuresQueryKey,
    queryFn: fetchIndexFailures,
    enabled,
    staleTime: 30_000,
    retry: (count, error) => !isUnauthorized(error) && count < 2,
  });
}
