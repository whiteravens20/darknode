// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(9));

// The world map shows the servers the run knows where the world puts them,
// the route the next connection takes, and the connection once it is up. A
// server is picked on the map, with the mouse or the keyboard, and dealt with
// like one in the list.
test('the map shows the known servers, the route and the connection', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });
  await panel.getByRole('tab', { name: 'Map' }).click();
  const map = panel.getByRole('group', { name: 'World map' });

  await test.step('the map holds the addresses a new agent has, and nothing else', async () => {
    await expect(map.getByRole('button')).toHaveCount(5);
  });

  await test.step('a server is named with the pointer on it, and only then', async () => {
    const name = map.getByText('InterNIC Registry', { exact: true });
    await expect(name).toBeHidden();
    await map.getByRole('button', { name: /^InterNIC Registry, / }).hover();
    await expect(name).toBeVisible();
    await page.mouse.move(0, 0);
    await expect(name).toBeHidden();
  });

  await test.step('a server picked on the map is added to the route', async () => {
    await map.getByRole('button', { name: /^DarkNode Practice Machine, 10\.0\.0\.1,/ }).click();
    await panel.getByRole('button', { name: 'Add to the route' }).click();
    await expect(screen(page).getByText('> bounce add 10.0.0.1')).toBeVisible();
    await expect(
      map.getByRole('button', { name: /^DarkNode Practice Machine, .*on your route/ }),
    ).toBeVisible();
    await expect(panel).toContainText('Route: your gateway → DarkNode Practice Machine');
  });

  await test.step('the servers next to the picked one can be picked too', async () => {
    // The picked server's name is written over its neighbours, and takes
    // none of their clicks.
    const branch = map.getByRole('button', { name: /^Meridian Savings, Branch Terminal, / });
    await branch.click();
    await expect(branch).toHaveAttribute('aria-pressed', 'true');
    // And from the keyboard.
    const register = map.getByRole('button', { name: /^InterNIC Registry, / });
    await register.focus();
    await page.keyboard.press('Enter');
    await expect(register).toHaveAttribute('aria-pressed', 'true');
    await branch.focus();
    await page.keyboard.press('Enter');
    await expect(branch).toHaveAttribute('aria-pressed', 'true');
  });

  await test.step('connecting from the map shows the connection, and the map draws it', async () => {
    await panel.getByRole('button', { name: 'Connect' }).click();
    await expect(screen(page).getByText('> connect 172.16.10.9')).toBeVisible();
    await expect(panel.getByRole('tab', { name: 'Connection' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await panel.getByRole('tab', { name: 'Map' }).click();
    await expect(
      map.getByRole('button', { name: /^Meridian Savings, Branch Terminal, .*connected/ }),
    ).toBeVisible();
  });

  await test.step('the map spreads over the terminal, and folds back with Esc or a button', async () => {
    const field = page.getByLabel('Command');
    await panel.getByRole('button', { name: 'Enlarge' }).click();
    const spread = await map.boundingBox();
    expect(spread?.width ?? 0).toBeGreaterThan(500);
    // Out of sight under the map, the command line does not take the keys.
    await expect(field).not.toBeFocused();
    await page.keyboard.press('Escape');
    await expect(panel.getByRole('button', { name: 'Enlarge' })).toBeVisible();
    await expect(field).toBeFocused();

    await panel.getByRole('button', { name: 'Enlarge' }).click();
    await panel.getByRole('button', { name: 'Back to the terminal (Esc)' }).click();
    await expect(panel.getByRole('button', { name: 'Enlarge' })).toBeVisible();
    await expect(field).toBeFocused();
  });
});
