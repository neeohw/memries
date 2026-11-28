export type IndexPhase =
  'not_started' | 'queued' | 'running' | 'complete' | 'complete_with_errors' | 'stopped' | 'failed';

export type IndexStatus = {
  status: IndexPhase;
  prefix: string;
  /** Folders feeding this library; 0 means nothing is connected yet. */
  sources?: number;
  discovered: number;
  processed: number;
  indexed: number;
  skipped: number;
  failed: number;
  error?: string;
};

export function shouldPoll(status: IndexStatus): boolean {
  return status.status === 'queued' || status.status === 'running';
}

/**
 * A run just ended, so the lists it may have changed are stale.
 *
 * Any ending counts, including a failure or a stop: both leave photos behind
 * that were not there before (ADR 0004).
 */
export function shouldInvalidatePhotos(prev: IndexStatus | undefined, next: IndexStatus): boolean {
  return !!prev && shouldPoll(prev) && !shouldPoll(next);
}

/** Percentage of discovered files processed, or 0 before discovery finishes. */
export function indexProgress(status: IndexStatus): number {
  if (status.discovered <= 0) return 0;
  return Math.min(100, Math.round((status.processed / status.discovered) * 100));
}
