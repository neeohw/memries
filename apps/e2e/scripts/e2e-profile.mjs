/**
 * Playwright run profile: one worker, headless, everywhere.
 *
 * The desktop profile ran four workers against one stack, which worked while
 * each worker owned its own photo folder and its own slice of the catalog.
 * A server-wide library (ADR 0020) ends that: there is one set of Photos, one
 * `idx_photos_hash` over all of them, and one Folder pointing at one directory
 * on disk. Three scenarios mutate that directory — `set-exif`, `remove-photo`,
 * `relocate-photo` — and each follows the mutation with a scan of the whole
 * library, so run two of them at once and one scan observes the other's
 * half-finished state. Parallelism is not available again until the suite
 * either gets a stack per worker or stops mutating shared fixtures.
 *
 * Both profiles are headless. A headed Chromium is a real desktop
 * application: the window server brings it to the front when it launches, and
 * Playwright has no way to ask for a background window, so a run steals focus
 * every few seconds and makes the machine unusable for anything else.
 *
 * `pnpm test:headed` passes --headed when you actually want to watch a run.
 */
export function resolveE2ePlaywrightProfile(env = process.env) {
  const inCI = Boolean(env.CI);
  if (inCI) {
    return {
      inCI: true,
      fullyParallel: false,
      workers: 1,
      retries: 4,
      forbidOnly: true,
      headless: true,
      trace: 'on-first-retry',
      screenshot: 'only-on-failure',
      reporter: [['list'], ['github']],
    };
  }
  return {
    inCI: false,
    fullyParallel: false,
    workers: 1,
    retries: 0,
    forbidOnly: false,
    headless: true,
    trace: 'off',
    screenshot: 'off',
    reporter: 'list',
  };
}
