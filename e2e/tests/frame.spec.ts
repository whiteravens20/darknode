// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { breakIn, command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(12));

// A new agent's first board holds a contract to frame the manager of their
// own branch. Its evidence arrives with it, and is planted from the Files tab
// in a directory picked from the server's own; the panel never says which
// directory is his. Once no copy is left, another can be bought, which asks
// first; once his files hold the evidence, the contract pays.
test('somebody is framed from the panel', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const line = page.getByLabel('Command');
  const evidence = panel.getByRole('region', { name: 'Evidence for this server' });
  let number = '';

  await test.step('the first board has somebody to frame, and the evidence comes with it', async () => {
    await panel.getByRole('tab', { name: 'Contracts' }).click();
    await panel.getByRole('button', { name: 'Look at the board' }).click();
    const offer = panel.getByRole('listitem').filter({ hasText: 'frame Edwin Marr' });
    number = /#(\d+)/.exec(await offer.innerText())?.[1] ?? '';
    expect(number, 'the board offers the frame').not.toBe('');
    await offer.getByRole('button', { name: 'Accept' }).click();
    await expect(screen(page).getByText(`> mission accept ${number}`)).toBeVisible();
    await expect(
      screen(page).getByText(/The client sent cash-count\.xls to your gateway/),
    ).toBeVisible();
    // The terminal finishes what the evidence is called, and the word that
    // buys another copy.
    await line.fill('plant c');
    await line.press('Tab');
    await expect(line).toHaveValue('plant cash-count.xls ');
    await line.fill('mission ev');
    await line.press('Tab');
    await expect(line).toHaveValue('mission evidence ');
    await line.fill('');
  });

  await test.step('evidence is shown on the server it is meant for, and only there', async () => {
    await command(page, 'connect 10.0.0.2');
    await panel.getByRole('tab', { name: 'Files' }).click();
    await expect(panel.getByRole('listitem').filter({ hasText: '/help/start.txt' })).toBeVisible();
    await expect(evidence).toBeHidden();
    await command(page, 'disconnect');
  });

  await test.step('the evidence is planted from the Files tab, where the player picks', async () => {
    await command(page, 'connect 172.16.10.9');
    await breakIn(page);
    await panel.getByRole('tab', { name: 'Files' }).click();
    const piece = evidence.getByRole('listitem').filter({ hasText: 'cash-count.xls' });
    await expect(piece).toContainText(`for contract #${number} · frame Edwin Marr`);
    // Nothing goes anywhere until a directory is picked, and the list of
    // directories is the server's, his among the others.
    const plant = piece.getByRole('button', { name: 'Plant' });
    await expect(plant).toBeDisabled();
    const where = piece.getByLabel('Directory for cash-count.xls');
    await expect(where.getByRole('option')).toContainText(['/home/emarr', '/home/tvale']);
    // A click on the list keeps the keyboard there.
    await where.click();
    await expect(where).toBeFocused();
    await page.keyboard.press('Escape');
    await where.selectOption('/home/emarr');
    await plant.click();
    await expect(screen(page).getByText('> plant cash-count.xls /home/emarr')).toBeVisible();
    await expect(line).toBeFocused();
    const planted = panel.getByRole('listitem').filter({ hasText: '/home/emarr/cash-count.xls' });
    await expect(planted).toContainText('planted by you');
    await expect(planted.getByRole('button', { name: 'Copy to your gateway' })).toBeHidden();
  });

  await test.step('with no copy left, another is offered, and asked for first', async () => {
    const piece = evidence.getByRole('listitem').filter({ hasText: 'cash-count.xls' });
    await expect(piece).toContainText('Planted. A copy in the wrong place is used up.');
    await piece.getByRole('button', { name: /^Order another copy for \$[\d,]+…$/ }).click();
    await piece.getByRole('button', { name: 'Not now' }).click();
    await expect(screen(page).getByText(`> mission evidence ${number}`)).toBeHidden();
    await piece.getByRole('button', { name: /^Order another copy/ }).click();
    await piece.getByRole('button', { name: 'Buy', exact: true }).click();
    await expect(screen(page).getByText(`> mission evidence ${number}`)).toBeVisible();
    // This one is where it should be, so the client sells none.
    await expect(
      screen(page).getByText("cash-count.xls is among Edwin Marr's own files already."),
    ).toBeVisible();
  });

  await test.step('the contract pays once his own files hold the evidence', async () => {
    await command(page, `mission submit ${number}`);
    await expect(screen(page).getByText(/Delivered\./)).toBeVisible();
    await expect(evidence).toBeHidden();
  });
});
