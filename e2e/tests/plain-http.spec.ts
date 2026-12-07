// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { agentName, password } from './helpers';
import { ownNetwork } from './instance';

// The test server answers under a name of its own, which the browser does not
// trust the way it trusts localhost: a page there is what an instance served
// over plain HTTP at a network address is.
test.use({
  ...ownNetwork(13),
  launchOptions: { args: ['--host-resolver-rules=MAP darknode.test 127.0.0.1'] },
});

// Over plain HTTP the browser will not do the work a sign-up needs. The page
// says so before anything is typed, and a sign-up tried all the same says why
// it failed rather than that something went wrong.
test('over plain HTTP the page says why an account cannot be made', async ({ page, baseURL }) => {
  const port = new URL(baseURL ?? '').port;
  await page.goto(`http://darknode.test:${port}/`);
  expect(await page.evaluate<boolean>('window.isSecureContext')).toBe(false);
  await expect(page.getByText('This instance is served over plain HTTP')).toBeVisible();

  await page.getByRole('button', { name: 'New agent' }).click();
  await page.getByLabel('Agent name').fill(agentName());
  await page.getByLabel('New password').fill(password);
  await page.locator('form').getByRole('button', { name: 'Create the account' }).click();
  await expect(page.getByText('A page served over plain HTTP cannot do this.')).toBeVisible();
  await expect(page.getByText('Something went wrong.')).toBeHidden();
});
