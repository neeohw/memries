import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { resolveE2ePlaywrightProfile } from './e2e-profile.mjs';

describe('resolveE2ePlaywrightProfile', () => {
  // One worker locally, not four. The suite's three mutating scenarios edit
  // one shared fixture folder and rescan the whole library afterwards, so two
  // of them at once means one scan reading the other's half-done state.
  it('runs one local worker, headless, with no retries when CI is unset', () => {
    assert.deepEqual(resolveE2ePlaywrightProfile({}), {
      inCI: false,
      fullyParallel: false,
      workers: 1,
      retries: 0,
      forbidOnly: false,
      headless: true,
      trace: 'off',
      screenshot: 'off',
      reporter: 'list',
    });
  });

  it('adds retries, traces and the github reporter when CI is set', () => {
    assert.deepEqual(resolveE2ePlaywrightProfile({ CI: 'true' }), {
      inCI: true,
      fullyParallel: false,
      workers: 1,
      retries: 4,
      forbidOnly: true,
      headless: true,
      trace: 'on-first-retry',
      screenshot: 'only-on-failure',
      reporter: [['list'], ['github']],
    });
  });
});
