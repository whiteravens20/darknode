// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(8));

/** literal makes a piece of text safe to put in a regular expression. */
function literal(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

// The work, the money and the programs are panels too. Each click is the
// command a player would type, and a click that cannot be undone and costs
// something — a contract dropped, money spent — asks first.
test('the contracts, the bank and the programs are in the panel', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });

  /** takeOn accepts the first contract on offer that a new agent can take. */
  async function takeOn(): Promise<string> {
    const offer = panel
      .getByRole('listitem')
      .filter({ has: page.getByRole('button', { name: 'Accept' }) })
      .first();
    const text = await offer.innerText();
    const found =
      /#(\d+)\s+((?:steal|destroy) \S+|set \S+ to [^\n]+? in \S+|frame [^\n$]+?(?=\s*(?:\$|\n)))[\s\S]*?\non ([^\n]+?)(?: \(| ·|\n|$)/.exec(
        text,
      );
    if (!found) throw new Error(`no number, work and target in:\n${text}`);
    const [, number, work, target] = found;
    await offer.getByRole('button', { name: 'Accept' }).click();
    await expect(screen(page).getByText(`> mission accept ${number}`)).toBeVisible();
    // The contract taken on is the one in the row that was clicked.
    await expect(
      screen(page).getByText(
        new RegExp(`^Taken on: ${literal(work ?? '')} on ${literal(target ?? '')} at `),
      ),
    ).toBeVisible();
    return number ?? '';
  }

  await test.step('the board is dealt the first time somebody looks at it', async () => {
    await panel.getByRole('tab', { name: 'Contracts' }).click();
    await expect(panel).toContainText('Nobody has looked at the board yet');
    await panel.getByRole('button', { name: 'Look at the board' }).click();
    await expect(screen(page).getByText('> missions')).toBeVisible();
    await expect(panel.getByRole('button', { name: 'Accept' }).first()).toBeVisible();
  });

  await test.step('the factions see a new agent as nothing either way', async () => {
    await expect(panel.getByRole('list', { name: 'Factions' }).getByRole('meter')).toHaveCount(4);
    for (const name of ['Corporate', 'Government', 'Underground', 'Academic']) {
      await expect(panel.getByRole('meter', { name: `${name} standing` })).toHaveAttribute(
        'aria-valuetext',
        '0, neutral',
      );
    }
    await command(page, 'factions');
    await expect(screen(page).getByText(/Hostile below -20, friendly above 20/)).toBeVisible();
  });

  await test.step('a contract is taken on, dropped after asking, and another taken on', async () => {
    const first = await takeOn();
    const mine = panel.getByRole('listitem').filter({ hasText: new RegExp(`#${first}\\s`) });
    await expect(mine.getByRole('button', { name: 'Hand in' })).toBeVisible();
    await mine.getByRole('button', { name: 'Abandon…' }).click();
    await mine.getByRole('button', { name: 'Keep it' }).click();
    await expect(screen(page).getByText(`> mission abandon ${first}`)).toBeHidden();
    await mine.getByRole('button', { name: 'Abandon…' }).click();
    await mine.getByRole('button', { name: 'Abandon', exact: true }).click();
    await expect(screen(page).getByText(`> mission abandon ${first}`)).toBeVisible();
    await expect(
      screen(page).getByText('Dropped. Whoever was paying will remember it.'),
    ).toBeVisible();
    await expect(mine).toBeHidden();

    const second = await takeOn();
    expect(second).not.toBe(first);

    // Connecting to the work from the board brings the connection up, where
    // the next click is.
    const work = panel.getByRole('listitem').filter({ hasText: new RegExp(`#${second}\\s`) });
    await work.getByRole('button', { name: 'Connect' }).click();
    await expect(panel.getByRole('tab', { name: 'Connection' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(page.getByTitle('Connection')).not.toHaveText('not connected');
    await panel.getByRole('button', { name: 'Disconnect' }).click();
    await expect(page.getByTitle('Connection')).toHaveText('not connected');
  });

  await test.step('the bank shows the account', async () => {
    await panel.getByRole('tab', { name: 'Bank' }).click();
    const account = panel.getByRole('row').filter({ hasText: 'Meridian Savings' });
    await expect(account).toContainText('(yours)');
    await expect(account).toContainText('$100');
  });

  await test.step('a program is bought only after asking, and only with the money for it', async () => {
    await panel.getByRole('tab', { name: 'Software' }).click();
    // A program is one line, its name and the version owned, until it is
    // opened on what it does and on its versions. Every version says what it
    // is for, the one owned and each for sale: how far a program that breaks
    // a layer reaches, what a version needs of the gateway, and what one that
    // reaches no further gives.
    const breaker = panel.getByRole('button', { name: /^PassBreaker/ });
    await expect(breaker).toContainText('v1');
    await expect(breaker).toHaveAttribute('aria-expanded', 'false');
    const breakerVersions = panel.getByRole('list', { name: 'Versions of PassBreaker' });
    await expect(breakerVersions).toHaveCount(0);
    await breaker.click();
    await expect(breaker).toHaveAttribute('aria-expanded', 'true');
    const breakers = breakerVersions.getByRole('listitem');
    await expect(breakers.nth(0)).toContainText('v1 up to security 4 yours');
    await expect(breakers.nth(1)).toContainText('v2 up to security 7');
    await expect(breakers.nth(2)).toContainText('v3 any security · needs 8 GB of memory');
    await breaker.click();
    await expect(breakerVersions).toHaveCount(0);
    await panel.getByRole('button', { name: /^LogWiper/ }).click();
    const wipers = panel.getByRole('list', { name: 'Versions of LogWiper' }).getByRole('listitem');
    await expect(wipers.nth(0)).toContainText('v1 leaves a mark where each line was yours');
    await expect(wipers.nth(1)).toContainText('v2 leaves nothing where a line was');
    const decrypterLine = panel.getByRole('button', { name: /^Decrypter/ });
    await expect(decrypterLine).toContainText('not yours');
    await decrypterLine.click();
    const decrypter = panel.getByRole('listitem').filter({ hasText: 'Decrypter' });
    await decrypter.getByRole('button', { name: 'Buy v1 for $3,000…' }).click();
    await decrypter.getByRole('button', { name: 'Not now' }).click();
    await expect(screen(page).getByText('> shop buy decrypter 1')).toBeHidden();
    await decrypter.getByRole('button', { name: 'Buy v1 for $3,000…' }).click();
    await decrypter.getByRole('button', { name: 'Buy', exact: true }).click();
    await expect(screen(page).getByText('> shop buy decrypter 1')).toBeVisible();
    await expect(
      screen(page).getByText('Decrypter v1 costs $3,000 and you have $100.'),
    ).toBeVisible();
  });

  await test.step('a connection opened while the shop is open leaves the shop open', async () => {
    await page.getByLabel('Command').fill('connect 10.0.0.2');
    await page.getByLabel('Command').press('Enter');
    await expect(page.getByTitle('Connection')).toHaveText(/^on DarkNode Handbook/);
    await expect(panel.getByRole('tab', { name: 'Software' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
  });

  await test.step('a faster processor is bought from the Gateway tab, after asking', async () => {
    await panel.getByRole('tab', { name: 'Gateway' }).click();
    const processors = panel.getByRole('region', { name: 'Faster processors' });
    const buy = processors.getByRole('button', { name: 'Buy 3.0 GHz for $4,000…' });
    await buy.click();
    await processors.getByRole('button', { name: 'Not now' }).click();
    await expect(screen(page).getByText('> shop buy cpu 3000')).toBeHidden();
    await buy.click();
    await processors.getByRole('button', { name: 'Buy', exact: true }).click();
    await expect(screen(page).getByText('> shop buy cpu 3000')).toBeVisible();
    await expect(
      screen(page).getByText('A 3.0 GHz processor costs $4,000 and you have $100.'),
    ).toBeVisible();
    // Memory the same way.
    const memory = panel.getByRole('region', { name: 'More memory' });
    await memory.getByRole('button', { name: 'Buy 8 GB for $6,000…' }).click();
    await memory.getByRole('button', { name: 'Buy', exact: true }).click();
    await expect(screen(page).getByText('> shop buy ram 8192')).toBeVisible();
    await expect(
      screen(page).getByText('8 GB of memory costs $6,000 and you have $100.'),
    ).toBeVisible();
  });

  await test.step('on a probed server beyond its reach, a first version says so', async () => {
    // Meridian Savings is security 6: beyond the first PassBreaker.
    await page.getByLabel('Command').fill('probe 172.16.10.1');
    await page.getByLabel('Command').press('Enter');
    await expect(screen(page).getByText(/^\s*Security\s+6$/m)).toBeVisible();
    await page.getByLabel('Command').fill('disconnect');
    await page.getByLabel('Command').press('Enter');
    await expect(page.getByTitle('Connection')).toHaveText('not connected');
    await page.getByLabel('Command').fill('connect 172.16.10.1');
    await page.getByLabel('Command').press('Enter');
    await expect(page.getByTitle('Connection')).toHaveText(/^on Meridian Savings \(/);
    await panel.getByRole('tab', { name: 'Connection' }).click();
    const password = panel.getByRole('listitem').filter({ hasText: 'password' });
    await expect(password).toContainText('PassBreaker v1 does not reach this server');
    await expect(password.getByRole('button')).toHaveCount(0);
  });
});
