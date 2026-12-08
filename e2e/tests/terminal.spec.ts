// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { signUp, terminal } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(4));

// The terminal is played from the keyboard. After a command the cursor stays
// in the command line, so the next one is typed straight away, with no click,
// and a line sent before the last one is answered waits its turn. A part of
// the screen can still be selected and copied, for a report: letting go of
// the mouse does not throw the selection away.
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

    // The columns line up, the longest name included: the branch terminal's
    // name once pushed what came after it out of line.
    const rows = (await terminal(page)).split('\n').filter((l) => l.includes('not probed'));
    expect(rows.length).toBeGreaterThan(1);
    expect(new Set(rows.map((l) => l.indexOf('not probed'))).size).toBe(1);
  });

  await test.step('a line sent while another is still answered waits its turn', async () => {
    // The server is slowed for a moment, so the second line is sure to be sent
    // while the first is still being answered.
    await page.route('**/api/cmd', async (route) => {
      await new Promise((done) => setTimeout(done, 500));
      await route.continue();
    });
    await page.keyboard.type('clear');
    await page.keyboard.press('Enter');
    await page.keyboard.type('status');
    await page.keyboard.press('Enter');
    await page.keyboard.type('servers');
    await page.keyboard.press('Enter');
    await expect(field).toHaveValue('');
    await expect(page.getByText(/ADDRESS\s+NAME/)).toBeVisible();
    const screen = await terminal(page);
    expect(screen.indexOf('STATUS')).toBeGreaterThan(-1);
    expect(screen.indexOf('STATUS')).toBeLessThan(screen.indexOf('ADDRESS'));
    await page.unroute('**/api/cmd');
  });

  await test.step('a line of the screen can be selected with the mouse', async () => {
    const heading = page.getByText('STATUS', { exact: true });
    // The terminal keeps the newest lines in sight; the player scrolls back
    // to an older one before selecting it.
    await heading.scrollIntoViewIfNeeded();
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

  await test.step('Tab finishes a word, and the line says what the command needs', async () => {
    await page.keyboard.type('con');
    await page.keyboard.press('Tab');
    await expect(field).toHaveValue('connect ');
    await expect(field).toHaveAccessibleDescription(
      'connect <ip> — connect to a server through your route',
    );

    // Two known addresses begin the same way: Tab goes as far as they agree
    // and names both.
    await page.keyboard.type('10.0.0.');
    await page.keyboard.press('Tab');
    await expect(field).toHaveValue('connect 10.0.0.');
    await expect(field).toHaveAccessibleDescription(/10\.0\.0\.1\s+10\.0\.0\.2/);
    await page.keyboard.type('2');
    await page.keyboard.press('Tab');
    await expect(field).toHaveValue('connect 10.0.0.2 ');
    await expect(field).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByTitle('Connection')).toHaveText(/^on DarkNode Handbook/);

    await page.keyboard.type('run p');
    await page.keyboard.press('Tab');
    await expect(field).toHaveValue('run pass_breaker ');
    await field.fill('');

    await page.keyboard.type('disconnect');
    await page.keyboard.press('Enter');
    await expect(page.getByTitle('Connection')).toHaveText('not connected');
    await page.keyboard.type('ls');
    await expect(field).toHaveAccessibleDescription(
      'ls — the files on the server you are on · needs a connection: `connect <ip>`',
    );
    await field.fill('');
  });
});
