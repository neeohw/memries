import { expect } from '@playwright/test';
import { Given, Then, openTab, signIn } from './fixtures';

Given('I am signed in', async ({ page }) => {
  await signIn(page);
});

// Opens Memories first rather than assuming it is on screen. The scan is
// started from the Folders page now (ADR 0024), so a scenario can arrive here
// from there, and this used to fail on the Folders heading with a message about
// missing memories.
Then('I should see my memories', async ({ page }) => {
  await openTab(page, 'Memories');
  await expect(page.getByRole('heading', { name: 'Your memries' })).toBeVisible();
  await expect(page.getByRole('button', { name: /Open (favorited )?photo/ }).first()).toBeVisible();
});
