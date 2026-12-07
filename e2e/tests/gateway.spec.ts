// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { breakIn, command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(14));

// A file taken stays on the gateway, where the server it came from is named,
// after the connection is gone, until the player deletes it — which asks
// first — from the Gateway tab, or with `gateway rm` in the terminal.
test('what is taken stays on the gateway until it is deleted', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });

  await command(page, 'connect 172.16.10.9');
  await breakIn(page);
  await command(page, 'cp /data/daybook.db');
  await expect(page.getByText(/daybook\.db is on your gateway/)).toBeVisible({ timeout: 30_000 });
  await command(page, 'disconnect');

  await panel.getByRole('tab', { name: 'Gateway' }).click();
  const copy = panel.getByRole('listitem').filter({ hasText: '/data/daybook.db' });
  await expect(copy).toContainText('from Meridian Savings, Branch Terminal');
  await command(page, 'gateway');
  await expect(
    screen(page).getByText(/\/data\/daybook\.db\s+3 MB\s+from Meridian Savings, Branch Terminal/),
  ).toBeVisible();

  await copy.getByRole('button', { name: 'Delete…' }).click();
  await copy.getByRole('button', { name: 'Keep it' }).click();
  await expect(screen(page).getByText('> gateway rm /data/daybook.db')).toBeHidden();
  await copy.getByRole('button', { name: 'Delete…' }).click();
  await copy.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(screen(page).getByText('> gateway rm /data/daybook.db')).toBeVisible();
  await expect(copy).toBeHidden();
  await expect(panel).toContainText('Nothing on your gateway but its programs.');
});
