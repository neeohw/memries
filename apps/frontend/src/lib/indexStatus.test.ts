import { describe, expect, it } from 'vitest';
import { indexProgress, shouldInvalidatePhotos, shouldPoll, type IndexStatus } from './indexStatus';

/** Like status(), but for the cases that care about the counts too. */
function counted(overrides: Partial<IndexStatus> = {}): IndexStatus {
  return { ...status('running'), ...overrides };
}

function status(phase: IndexStatus['status']): IndexStatus {
  return {
    status: phase,
    prefix: 'admin@example.com',
    discovered: 0,
    processed: 0,
    indexed: 0,
    skipped: 0,
    failed: 0,
  };
}

describe('index status decisions', () => {
  // Nothing here starts a run any more: loading the page must not put a
  // 1.9GB box through an 11,000-file walk, and the only trigger in the
  // interface is Scan on the Folders page (ADR 0004). `not_started` is
  // something the splash reports, not something it acts on.
  it('polls only while queued or running', () => {
    expect(shouldPoll(status('queued'))).toBe(true);
    expect(shouldPoll(status('running'))).toBe(true);
    expect(shouldPoll(status('complete'))).toBe(false);
    expect(shouldPoll(status('failed'))).toBe(false);
  });

  it('invalidates photos when a poll finishes', () => {
    expect(shouldInvalidatePhotos(status('running'), status('complete'))).toBe(true);
    expect(shouldInvalidatePhotos(undefined, status('complete'))).toBe(false);
    expect(shouldInvalidatePhotos(status('complete'), status('complete'))).toBe(false);
  });
});

describe('indexProgress', () => {
  it('is zero until discovery has a denominator', () => {
    expect(indexProgress(counted({ discovered: 0, processed: 0 }))).toBe(0);
  });

  it('rounds to whole percent', () => {
    expect(indexProgress(counted({ discovered: 3, processed: 1 }))).toBe(33);
  });

  // A tree that grew during the walk can report more processed than
  // discovered; the bar must not overflow.
  it('never exceeds 100', () => {
    expect(indexProgress(counted({ discovered: 10, processed: 14 }))).toBe(100);
  });
});
