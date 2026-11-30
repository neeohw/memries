import { spawnSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, type Locator, type Page } from '@playwright/test';
import { createBdd, test as base } from 'playwright-bdd';
import { ownerEmail } from '../scripts/owners.mjs';

export const test = base.extend({});

const e2eRoot = join(dirname(fileURLToPath(import.meta.url)), '..');
const prepareScript = join(e2eRoot, 'scripts', 'prepare-fixtures.mjs');

/**
 * The account this worker signs in as (ADR 0012).
 *
 * `parallelIndex`, not `workerIndex`: a worker that is restarted after a crash
 * gets a fresh `workerIndex` but keeps its parallel slot, so this stays within
 * the accounts the stack bootstrapped. Both profiles run one worker now, so in
 * practice this is always slot 0 — the mapping is kept because Albums and
 * favorites are still per-reader, which is what a second worker would need.
 */
export function currentOwner(): string {
  return ownerEmail(test.info().parallelIndex);
}

let restoreFixturesAfterTest = false;

export function markFixturesDirty() {
  restoreFixturesAfterTest = true;
}

/**
 * Runs the fixture script against the one fixture folder there is.
 *
 * The default is `prepare`, not the script's own default: bare
 * `prepare-fixtures` also creates the cache and catalog directories, which is
 * stack-up's business and not a scenario's.
 *
 * There is no `--owner` any more. Per-owner folders were how mutating
 * scenarios stayed out of each other's way, and a server-wide library made
 * them worse than useless: identical fixture bytes in four folders dedup to
 * one Photo row, so a deletion in one folder changed nothing the catalog could
 * see. One folder and one worker instead.
 */
export function runPrepareFixtures(args: string[] = ['prepare']) {
  const result = spawnSync(process.execPath, [prepareScript, ...args], {
    encoding: 'utf8',
    cwd: e2eRoot,
  });
  if (result.status !== 0) {
    throw new Error(result.stderr || result.stdout || 'prepare-fixtures failed');
  }
}

// The status and, when there is one, the reason. The poll below matches on
// the prefix, so appending the error cannot make a passing run read as
// failing — and a failing one stops reporting itself as the bare word
// "failed". A run that cannot even find the indexer binary says so here
// instead of leaving 70 scenarios to fail on an empty library.
async function indexStatus(page: Page): Promise<string> {
  const res = await page.request.get('/api/index/status');
  if (!res.ok()) return `http-${res.status()}`;
  const body = (await res.json()) as { status?: string; error?: string };
  const status = body.status ?? '';
  return body.error ? `${status}: ${body.error}` : status;
}

async function reindexOwner(page: Page) {
  const started = await page.request.post('/api/index');
  if (!started.ok() && started.status() !== 202) {
    throw new Error(`index start failed: ${started.status()} ${await started.text()}`);
  }
  await expect.poll(() => indexStatus(page), { timeout: 120_000 }).toMatch(/^complete/);
}

async function resetLibrary(page: Page) {
  const res = await page.request.post('/api/e2e/reset');
  if (!res.ok()) {
    throw new Error(`e2e reset failed: ${res.status()} ${await res.text()}`);
  }
}

export const { Given, When, Then, After } = createBdd(test);

After({ timeout: 180_000 }, async ({ page }) => {
  if (restoreFixturesAfterTest) {
    runPrepareFixtures();
    restoreFixturesAfterTest = false;
    await reindexOwner(page);
  }
  await resetLibrary(page);
});

// There is no sign-in form any more. A forward-auth proxy asserts who is
// asking and Memries reads it from a header (ADR 0032), so in the suite the
// test plays the proxy: it sets the header its worker's owner is known by.
// The stack's Caddy passes request headers through, which is what makes that
// work and is also why the stack is not a deployment anyone should copy.
export async function signIn(page: Page) {
  await page.context().setExtraHTTPHeaders({ 'Remote-Email': currentOwner() });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Your memries' })).toBeVisible({
    timeout: 120_000,
  });
}

export async function openTab(page: Page, tab: string) {
  await page.getByRole('button', { name: tab, exact: true }).filter({ visible: true }).click();
}

/**
 * Opens the Folders page, which is not a tab.
 *
 * The reading tabs — Memories, Favorites, Albums — are in the rail. The admin
 * area is behind the gear, labelled "Server settings" (ADR 0024), and the
 * Folders page is all it contains. These steps used to click a `Folders` tab
 * and had gone on doing so since that change: the click waited out its own
 * timeout against a button that is not in the document, which reported as a
 * scan that never reported progress.
 */
export async function openFolders(page: Page) {
  await page
    .getByRole('button', { name: 'Server settings' })
    .filter({ visible: true })
    .first()
    .click();
}

/** A pointer drag across the viewer's stage, which is what a swipe is. */
export async function dragViewer(page: Page, dx: number, dy: number) {
  const stage = page.locator('[data-viewer-stage]');
  await expect(stage).toBeVisible();
  const box = await stage.boundingBox();
  if (!box) throw new Error('viewer stage has no box');
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + dx, y + dy, { steps: 8 });
  await page.mouse.up();
}

/**
 * Moves to the neighbouring photo however this device offers it.
 *
 * The arrows are visually hidden on a touchscreen, because a phone swipes
 * (apps/frontend/src/styles/app.css). They stay in the accessibility tree, so
 * the locator still finds one — but it is a 1px box underneath the stage, and
 * clicking it fails with "[data-viewer-stage] intercepts pointer events"
 * rather than with anything that names the real situation.
 *
 * The step is the reader's intent. Which mechanism serves it is the device's
 * business, so this asks the button whether it is really on screen and swipes
 * when it is not.
 */
export async function stepPhoto(page: Page, direction: 'next' | 'previous') {
  const button = page.getByRole('button', {
    name: direction === 'next' ? 'Next photo' : 'Previous photo',
  });
  const box = await button.boundingBox();
  if (box && box.width > 8 && box.height > 8) {
    await button.click();
    return;
  }
  await dragViewer(page, direction === 'next' ? -90 : 90, 0);
}

export function photoByDay(page: Page, day: string): Locator {
  return page.getByRole('button', {
    name: new RegExp(`Open (favorited )?photo, ${escapeRegExp(day)}`),
  });
}

/** Viewer dialog is labelled by the capture title, not a fixed "Photo viewer" name. */
export function photoViewer(page: Page): Locator {
  return page.locator('[role="dialog"][data-viewer-day]');
}

export function photoActionsDialog(page: Page): Locator {
  return page.getByRole('dialog', { name: 'Photo actions' });
}

export function albumOpenButton(page: Page, name: string): Locator {
  return page.getByRole('button', { name: new RegExp(`Open album ${escapeRegExp(name)}`) });
}

type TimelineEl = HTMLElement & { __scrollToGroup?: (index: number) => void };

export async function scrollTimeline(page: Page, dy: number) {
  const timeline = page.locator('[data-timeline]').first();
  if (!(await timeline.count())) return;
  await timeline.evaluate((root, delta) => {
    const el = root as TimelineEl;
    const count = Number(el.getAttribute('data-group-count') || 0);
    if (el.__scrollToGroup && count > 0) {
      const current = Number(el.getAttribute('data-start-index') || 0);
      const next = delta < 0 ? 0 : Math.min(count - 1, current + 1);
      el.setAttribute('data-start-index', String(next));
      el.__scrollToGroup(next);
      return;
    }
    const nodes = [root, ...[...root.querySelectorAll('*')].reverse()];
    const scroller = nodes.find(
      (node) => node instanceof HTMLElement && node.scrollHeight - node.clientHeight > 8,
    );
    (scroller ?? root).scrollBy(0, delta);
  }, dy);
}

/**
 * Whether the photo is on screen and the timeline is showing its period.
 *
 * `isVisible()` alone is not enough, and used to be what `revealPhoto` stopped
 * on: `virtua` renders an overscan band outside the viewport and Playwright
 * calls an element visible as soon as it has a non-empty box, so the loop
 * could stop while a different group was still at the top of the list and
 * anything reading the pinned period label got a stale one.
 *
 * Two stopping points are correct, and they are the two the component itself
 * uses to pick that label: the photo's own section is the first one past the
 * scroller's top edge, or the list is scrolled to its end — where the final
 * group can never reach the top, because there is nothing below it to scroll
 * against.
 */
async function isCurrentGroup(photo: Locator): Promise<boolean> {
  if (!(await photo.count())) return false;
  return photo
    .evaluate((el) => {
      const root = el.closest('[data-timeline]');
      const own = el.closest('section[aria-labelledby^="period-"]');
      if (!root || !own) return false;

      const rootBox = root.getBoundingClientRect();
      const photoBox = el.getBoundingClientRect();
      const onScreen = photoBox.bottom > rootBox.top && photoBox.top < rootBox.bottom;
      if (!onScreen) return false;

      const sections = [...root.querySelectorAll('section[aria-labelledby^="period-"]')];
      const first = sections
        .filter((section) => section.getBoundingClientRect().bottom > rootBox.top + 1)
        .sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)[0];
      if (first === own) return true;

      const scroller = [root, ...root.querySelectorAll('*')].find(
        (node) => node.scrollHeight - node.clientHeight > 8,
      );
      if (!scroller) return false;
      const atEnd = scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop <= 2;
      return atEnd && own === sections[sections.length - 1];
    })
    .catch(() => false);
}

/**
 * Scrolls the timeline until the photo taken on `day` is the current group.
 *
 * Group by group, because the list is virtualized: the target may not be in
 * the DOM at all until the groups before it have been scrolled through. The
 * group count is re-read each pass, since reaching the end of the loaded
 * groups is what asks for the next page.
 */
export async function revealPhoto(page: Page, day: string): Promise<Locator> {
  const photo = photoByDay(page, day).first();
  const timeline = page.locator('[data-timeline]').first();
  const hasTimeline = (await timeline.count()) > 0;
  if (!hasTimeline) {
    await expect(photo).toBeVisible();
    await photo.evaluate((el) => el.scrollIntoView({ block: 'start', inline: 'nearest' }));
    return photo;
  }

  const groupCount = async () =>
    Number((await timeline.getAttribute('data-group-count').catch(() => '0')) || 0);

  // A hard ceiling so a library that keeps loading cannot spin here forever.
  const maxSteps = 200;
  for (let i = 0; i < maxSteps; i += 1) {
    if (await isCurrentGroup(photo)) return photo;
    const count = await groupCount();
    if (i >= Math.max(count, 24)) break;
    if (count > 0) {
      await timeline.evaluate((root, index) => {
        const el = root as TimelineEl;
        el.setAttribute('data-start-index', String(index));
        el.__scrollToGroup?.(index);
      }, i);
    } else {
      await scrollTimeline(page, 400);
    }
  }

  if (await isCurrentGroup(photo)) return photo;
  // Never found at all and found but never current are different failures;
  // they used to be reported as one.
  await expect(photo, `no photo from ${day} in the timeline`).toBeVisible();
  throw new Error(`scrolled the timeline but ${day} never became the current group`);
}

export function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export async function collectTimelineLabels(page: Page): Promise<string[]> {
  const timeline = page.locator('[data-timeline]');
  await expect(timeline).toBeVisible();
  const seen = new Set<string>();
  const order: string[] = [];
  for (let i = 0; i < 24; i += 1) {
    const labels = await timeline
      .getByRole('button', { name: /Open / })
      .evaluateAll((els) => els.map((el) => el.getAttribute('aria-label') ?? ''));
    for (const label of labels) {
      if (label && !seen.has(label)) {
        seen.add(label);
        order.push(label);
      }
    }
    await scrollTimeline(page, 320);
  }
  return order;
}
