// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { agentName, password } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(5));

// The sign-up form carries a field nobody sees. A person leaves it empty; a
// bot that fills in every field it finds does not, and the server refuses the
// sign-up. The page sent the field empty whatever it held, so only a bot that
// posted to the server by itself was ever caught.
test('a sign-up with the hidden field filled in is refused', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'New agent' }).click();
  await page.getByLabel('Agent name').fill(agentName());
  await page.getByLabel('New password').fill(password);
  const trap = page.locator('input[name="dn-extra"]');
  // A person's own tools must not fill it for them: autofill and the common
  // password managers are told to keep out.
  for (const [name, value] of [
    ['autocomplete', 'off'],
    ['data-1p-ignore', ''],
    ['data-lpignore', 'true'],
    ['data-bwignore', 'true'],
    ['data-form-type', 'other'],
  ] as const) {
    await expect(trap).toHaveAttribute(name, value);
  }
  await trap.fill('https://example.com', { force: true });
  await page.locator('form').getByRole('button', { name: 'Create the account' }).click();

  await expect(page.getByText('Registration failed.')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Your recovery codes' })).toBeHidden();
});
