// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(4));

// The terminal is played from the keyboard. After a command the cursor stays
// in the command line, so the next one is typed straight away, with no click.
// And a part of the screen can still be selected and copied, for a report:
// letting go of the mouse does not throw the selection away.
test('the keyboard stays in the command line, and the screen can be copied', async ({ page }) => {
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

  await test.step('a line of the screen can be selected with the mouse', async () => {
    const heading = page.getByText('STATUS', { exact: true });
    const box = await heading.boundingBox();
    if (!box) throw new Error('the STATUS line is not on the screen');
    await page.mouse.move(box.x + 1, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width - 1, box.y + box.height / 2, { steps: 5 });
    await page.mouse.up();
    // Read in the page, as text: this project's types do not describe the browser's window.
    const selected = String(await page.evaluate('String(window.getSelection())'));
    expect(selected).toContain('STATUS');
  });

  await test.step('a plain click on the screen brings the keyboard back to the line', async () => {
    await page.getByText(/ADDRESS\s+NAME/).click();
    await expect(field).toBeFocused();
  });
});
