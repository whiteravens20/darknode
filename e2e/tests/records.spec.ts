// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { breakIn, command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(11));

// The branch terminal of the agent's own bank keeps a loan application on
// file: the record every new agent can reach.
const RECORD = '/loans/application-3321.rec';

// A record read in the panel shows its fields under its text, and with root
// each one is changed in place: the command is printed in the terminal, and
// the record answers with the new value. A value the server refuses leaves
// the form open with what was typed and why. A change typed in the terminal
// closes what the panel shows, which is out of date.
test('a record is read and changed from the panel', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const line = page.getByLabel('Command');
  const contents = panel.getByRole('region', { name: `Contents of ${RECORD}` });
  const decision = contents.getByRole('textbox', { name: 'decision' });
  // The record's fields, by name, and what each holds.
  const names = contents.getByRole('term');
  const values = contents.getByRole('definition');

  await command(page, 'connect 172.16.10.9');
  await breakIn(page);

  await test.step('a record read in the panel shows its fields under its text', async () => {
    await panel.getByRole('tab', { name: 'Files' }).click();
    const row = panel.getByRole('listitem').filter({ hasText: RECORD });
    await row.getByRole('button', { name: 'Read' }).click();
    await expect(screen(page).getByText(`> cat ${RECORD}`)).toBeVisible();
    await expect(contents).toContainText('Loan application 3321');
    // The text wraps at the edge of the panel, not where the file breaks it.
    expect(await contents.locator('pre').innerText()).toContain(
      'over four years. The applicant has banked here',
    );
    await expect(names).toHaveText(['decision', 'rate']);
    await expect(values).toHaveText([/^refused/, /^14\.9/]);
  });

  await test.step('a field is changed in place, and what is typed stays in it', async () => {
    await contents.getByRole('button', { name: 'Edit decision' }).click();
    // A click into the field keeps the keyboard there.
    await decision.click();
    await page.keyboard.press('ControlOrMeta+a');
    await page.keyboard.type('approved');
    await expect(decision).toHaveValue('approved');
    await expect(line).toHaveValue('');

    await page.keyboard.press('Enter');
    await expect(screen(page).getByText(`> edit ${RECORD} decision="approved"`)).toBeVisible();
    await expect(contents).toContainText(`decision in ${RECORD} now reads "approved".`);
    await expect(values).toHaveText([/^approved/, /^14\.9/]);
    await expect(decision).toBeHidden();
    // The next thing typed is a command again.
    await expect(line).toBeFocused();
  });

  await test.step('a value refused leaves the form open, with what was typed and why', async () => {
    // Quotes are the value's own, not the command's: the server says what a
    // field may hold.
    await contents.getByRole('button', { name: 'Edit decision' }).click();
    await page.keyboard.type('"granted"');
    await contents.getByRole('button', { name: 'Save' }).click();
    await expect(contents).toContainText('A field takes letters, digits, spaces');
    await expect(decision).toHaveValue('"granted"');
    await expect(decision).toBeFocused();
    // What was typed comes back as it was, not picked: one key more mends it
    // instead of throwing it away.
    await page.keyboard.press('Backspace');
    await expect(decision).toHaveValue('"granted');
    await expect(contents).toContainText('Loan application 3321');

    await contents.getByRole('button', { name: 'Cancel' }).click();
    await expect(decision).toBeHidden();
    await expect(values).toHaveText([/^approved/, /^14\.9/]);
  });

  await test.step('a change typed in the terminal closes what the panel shows', async () => {
    await command(page, `edit ${RECORD} decision=refused`);
    await expect(contents).toBeHidden();
    const row = panel.getByRole('listitem').filter({ hasText: RECORD });
    await row.getByRole('button', { name: 'Read' }).click();
    await expect(values).toHaveText([/^refused/, /^14\.9/]);
  });
});
