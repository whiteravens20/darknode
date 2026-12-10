// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { command, screen, signUp, terminal } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(7));

// The panels beside the terminal are a set of shortcuts. Every click sends the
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
    // AddressProbe takes its time, one server at a time.
    await expect(branch).toContainText('AddressProbe at work');
    await expect(branch.getByRole('button', { name: 'Stop' })).toBeVisible();
    const handbook = panel.getByRole('listitem').filter({ hasText: '10.0.0.2' });
    await expect(handbook.getByRole('button', { name: 'Probe' })).toBeDisabled();
    await expect(page.getByTitle('Running programs')).toContainText('AddressProbe');
    await expect(branch).toContainText('BANK · security 2 · password');
    await expect(page.getByTitle('Running programs')).toBeHidden();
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

  await test.step('the files and the log of the server are in the panel too', async () => {
    await panel.getByRole('tab', { name: 'Files' }).click();
    const opening = panel.getByRole('listitem').filter({ hasText: '/pub/opening.txt' });
    await opening.getByRole('button', { name: 'Read' }).click();
    await expect(screen(page).getByText('> cat /pub/opening.txt')).toBeVisible();
    // What is in the file opens in the panel; the terminal says where it
    // went, and does not print it twice.
    const contents = panel.getByRole('region', { name: 'Contents of /pub/opening.txt' });
    await expect(contents).toContainText('Branch hours and the forms');
    await expect(screen(page).getByText('Shown in the panel.')).toBeVisible();
    expect(await terminal(page)).not.toContain('Branch hours and the forms');
    await contents.getByRole('button', { name: 'Close' }).click();
    await expect(contents).toBeHidden();

    const daybook = panel.getByRole('listitem').filter({ hasText: '/data/daybook.db' });
    await daybook.getByRole('button', { name: 'Copy to your gateway' }).click();
    await expect(screen(page).getByText('> cp /data/daybook.db')).toBeVisible();
    await expect(daybook).toContainText('on your gateway', { timeout: 30_000 });
    await expect(daybook.getByRole('button', { name: 'Copy to your gateway' })).toBeHidden();

    // Reading what needs root is an act the log keeps; reading what is
    // published under /pub is not.
    await command(page, 'cat /sys/terminal.cfg');

    // Destroying a file asks first, and sends nothing until it is answered.
    const config = panel.getByRole('listitem').filter({ hasText: '/sys/terminal.cfg' });
    await config.getByRole('button', { name: 'Destroy…' }).click();
    await config.getByRole('button', { name: 'Keep it' }).click();
    await expect(screen(page).getByText('> rm /sys/terminal.cfg')).toBeHidden();
    // Answering sends nothing, and the keyboard is back in the command line.
    await page.keyboard.type('tools');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('> tools')).toBeVisible();
    await config.getByRole('button', { name: 'Destroy…' }).click();
    await config.getByRole('button', { name: 'Destroy', exact: true }).click();
    await expect(screen(page).getByText('> rm /sys/terminal.cfg')).toBeVisible();
    await expect(config).toBeHidden();

    // The log holds every one of those acts, and the panel clears it.
    await panel.getByRole('tab', { name: 'Log' }).click();
    const log = panel.getByRole('table');
    for (const act of ['ROOT', 'READ', 'COPY', 'DELETE']) {
      await expect(log.getByRole('cell', { name: act, exact: true }).first()).toBeVisible();
    }
    await panel.getByRole('button', { name: 'Wipe it with LogWiper v1' }).click();
    await expect(screen(page).getByText('> log wipe')).toBeVisible();
    // A second a line, and a busy runner slows the game down with it.
    await expect(log.getByRole('cell', { name: 'stands' })).toHaveCount(0, { timeout: 30_000 });
    // The first LogWiper leaves a mark where each line was.
    await expect(log.getByRole('cell', { name: 'entry deleted' }).first()).toBeVisible();
    await expect(log.getByRole('cell', { name: 'ROOT', exact: true })).toHaveCount(0);
    await expect(panel.getByRole('button', { name: 'Wipe it with LogWiper v1' })).toBeHidden();
  });

  await test.step('disconnecting brings the servers back, with the root that was won', async () => {
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await panel.getByRole('button', { name: 'Disconnect' }).click();
    await expect(screen(page).getByText('> disconnect')).toBeVisible();
    await expect(panel.getByRole('tab', { name: 'Servers' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(branch).toContainText('root');
  });

  await test.step('a public service is read, not broken into', async () => {
    const handbook = panel.getByRole('listitem').filter({ hasText: '10.0.0.2' });
    // It is known for one at a glance, and never offered as a relay.
    await expect(handbook).toContainText('public service');
    await expect(handbook.getByRole('button', { name: 'Add to the route' })).toHaveCount(0);
    await handbook.getByRole('button', { name: 'Connect' }).click();
    await expect(panel.getByText('a public service', { exact: true })).toBeVisible();
    // Nothing on it needs root, so nothing is offered to open.
    await expect(panel.getByRole('button', { name: /^Run / })).toHaveCount(0);
    await panel.getByRole('tab', { name: 'Files' }).click();
    const start = panel.getByRole('listitem').filter({ hasText: '/help/start.txt' });
    await start.getByRole('button', { name: 'Read' }).click();
    await expect(screen(page).getByText('> cat /help/start.txt')).toBeVisible();
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await panel.getByRole('button', { name: 'Disconnect' }).click();
    await expect(panel.getByRole('tab', { name: 'Servers' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
  });

  await test.step('a click in the panel that sends nothing gives the keyboard back too', async () => {
    // Picking a tab sends no command, and the next thing typed still is one.
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await page.keyboard.type('whoami');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('> whoami')).toBeVisible();
    // So does a click on an empty part of a panel. The answer to a command
    // gives the keyboard back to the line too, so it is waited for first.
    await expect(field).toHaveAttribute('aria-busy', 'false');
    await panel.getByRole('tab', { name: 'Bank' }).focus();
    await expect(field).not.toBeFocused();
    await panel.getByRole('tabpanel').click({ position: { x: 4, y: 4 } });
    await expect(field).toBeFocused();
    await page.keyboard.type('help');
    await page.keyboard.press('Enter');
    await expect(screen(page).getByText('> help')).toBeVisible();
  });
});
