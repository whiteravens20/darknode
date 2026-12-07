// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { screen, signUp, terminal } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(7));

// The panel beside the terminal is a set of shortcuts. Every click sends the
// command a player would type: it is printed in the terminal and kept in its
// history, and the server decides what it does exactly as for a typed line.
test('the panel sends the commands a player would type', async ({ page }) => {
  await signUp(page);
  const field = page.getByLabel('Command');
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const branch = panel.getByRole('listitem').filter({ hasText: '172.16.10.9' });

  await test.step('a probe from the list is the probe command, printed and remembered', async () => {
    await expect(branch).toContainText('not probed');
    await branch.getByRole('button', { name: 'Probe' }).click();
    await expect(screen(page).getByText('> probe 172.16.10.9')).toBeVisible();
    await expect(branch).toContainText('BANK · security 2 · password');
    await expect(branch.getByRole('button', { name: 'Probe' })).toBeHidden();
    // The keyboard is back in the command line, and the click is in the history.
    await expect(field).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(field).toHaveValue('probe 172.16.10.9');
    await field.fill('');
  });

  await test.step('a click neither takes the keyboard nor throws away what is being typed', async () => {
    // The server is slowed for a moment, so the keys pressed after the click
    // arrive while its command is still being answered.
    await page.route('**/api/cmd', async (route) => {
      await new Promise((done) => setTimeout(done, 500));
      await route.continue();
    });
    await page.keyboard.type('sta');
    const practice = panel.getByRole('listitem').filter({ hasText: '10.0.0.1' });
    await practice.getByRole('button', { name: 'Add to the route' }).click();
    // At once, with the click's command still being answered: the keys go on
    // into the line that was being typed, and Enter sends that line rather
    // than pressing the button a second time.
    await page.keyboard.type('tus');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('STATUS', { exact: true })).toBeVisible();
    await expect(field).toBeFocused();
    const printed = await terminal(page);
    expect(printed.split('> bounce add 10.0.0.1').length - 1, 'the click ran once').toBe(1);
    expect(printed.indexOf('> bounce add 10.0.0.1')).toBeLessThan(printed.indexOf('> status'));
    await page.unroute('**/api/cmd');

    await expect(panel).toContainText(
      'your gateway → DarkNode Practice Machine → the server you connect to',
    );
    await panel.getByRole('button', { name: 'Clear the route' }).click();
    await expect(screen(page).getByText('Route cleared.')).toBeVisible();
    await expect(panel.getByRole('button', { name: 'Clear the route' })).toBeHidden();
  });

  await test.step('connecting brings the connection up, with the program for each layer', async () => {
    await branch.getByRole('button', { name: 'Connect' }).click();
    await expect(screen(page).getByText('> connect 172.16.10.9')).toBeVisible();
    await expect(panel.getByRole('tab', { name: 'Connection' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(panel).toContainText('Meridian Savings, Branch Terminal');
    const passwordLayer = panel.getByRole('listitem').filter({ hasText: 'password' });
    await passwordLayer.getByRole('button', { name: 'Run PassBreaker v1' }).click();
    await expect(screen(page).getByText('> run pass_breaker')).toBeVisible();
    await expect(panel.getByRole('progressbar', { name: 'PassBreaker progress' })).toBeVisible();
    await expect(panel.getByRole('progressbar', { name: 'Trace' })).toBeVisible();
    await expect(passwordLayer).toContainText('open', { timeout: 30_000 });
    await expect(panel.getByText('root', { exact: true })).toBeVisible();
  });

  await test.step('disconnecting brings the servers back, with the root that was won', async () => {
    await panel.getByRole('button', { name: 'Disconnect' }).click();
    await expect(screen(page).getByText('> disconnect')).toBeVisible();
    await expect(panel.getByRole('tab', { name: 'Servers' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(branch).toContainText('root');
  });

  await test.step('the panel can be put away and brought back', async () => {
    await panel.getByRole('button', { name: 'Hide the panel' }).click();
    await expect(panel).toBeHidden();
    await page.getByRole('button', { name: 'Show the panel' }).click();
    await expect(panel).toBeVisible();
  });

  await test.step('a click in the panel that sends nothing gives the keyboard back too', async () => {
    // Picking a tab sends no command, and the next thing typed still is one.
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await page.keyboard.type('whoami');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('> whoami')).toBeVisible();
    // So does putting the panel away and bringing it back.
    await panel.getByRole('button', { name: 'Hide the panel' }).click();
    await page.getByRole('button', { name: 'Show the panel' }).click();
    await page.keyboard.type('help');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('> help')).toBeVisible();
  });
});
