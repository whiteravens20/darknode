// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(4));

// The terminal is played from the keyboard. After a command the cursor stays
// in the command line, so the next one is typed straight away, with no click.
test('the keyboard stays in the command line', async ({ page }) => {
  await signUp(page);
  const field = page.getByLabel('Command');

  await test.step('after a command the next one is typed without a click', async () => {
    await expect(field).toBeFocused();
    await page.keyboard.type('status');
    await page.keyboard.press('Enter');
    await expect(page.getByText('STATUS', { exact: true })).toBeVisible();
    await expect(field).toBeFocused();

    await page.keyboard.type('servers');
    await page.keyboard.press('Enter');
    await expect(page.getByText(/ADDRESS\s+NAME/)).toBeVisible();
    await expect(field).toBeFocused();
  });

  await test.step('a plain click on the screen brings the keyboard back to the line', async () => {
    await page.getByText(/ADDRESS\s+NAME/).click();
    await expect(field).toBeFocused();
  });
});
