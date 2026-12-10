// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { breakIn, command, screen, signUp, terminal } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(6));

// A run that ends says how it ended and what it came to, and goes on saying
// it until a new run starts — to a player who was away when it ended as much
// as to one who saw it. The quickest way to an ending is the dirty break-in
// with no relay at all, three times over: the bank reads its log, the trail
// leads straight from the target to the player's own gateway, and the police
// book the agent for it. The run goes on after the first two entries; the
// third is prison.
test('a run that ends says how, until a new one starts', async ({ page }) => {
  await signUp(page);
  const field = page.getByLabel('Command');
  const over = page.getByRole('region', { name: 'This run is over' });
  const visit = async (n: number) => {
    await command(page, 'connect 172.16.10.9');
    await breakIn(page);
    await command(page, 'cp /data/daybook.db');
    await expect(page.getByText(/daybook\.db is on your gateway/).nth(n - 1)).toBeVisible({
      timeout: 30_000,
    });
    await command(page, 'disconnect');
    await expect(
      page.getByText(/Disconnected from Meridian Savings, Branch Terminal/).nth(n - 1),
    ).toBeVisible();
  };

  await test.step('the branch terminal is taken twice with nothing in the way of the trail', async () => {
    for (const n of [1, 2]) {
      await visit(n);
      // A bank reads its log within twelve seconds of play, and with no
      // relay the first step of the walk is the gateway.
      await expect(
        page.getByText(/City Police booked you: \S+ data theft at Meridian Savings/).nth(n - 1),
      ).toBeVisible({
        timeout: 60_000,
      });
      await expect(over).toBeHidden();
    }
    await expect(page.getByText(/2 entries stand on your record/)).toBeVisible();
  });

  await test.step('the third time the police come, and the screen says why the run is over', async () => {
    await visit(3);
    const prison = page.getByText(
      /That is entry number 3 on your record\. City Police came for you\./,
    );
    await expect(prison).toBeVisible({ timeout: 60_000 });
    await expect(over).toBeVisible();
    // The screen above the terminal does not push the news it follows out
    // of sight.
    await expect(prison).toBeInViewport();
    await expect(over).toContainText('The police booked you a third time, and locked you up.');
    await expect(over).toContainText(/Contracts\s*0 done, \$0 paid/);
    // The keyboard stays in the command line, so a line being typed as the
    // run ended is not sent to a button instead.
    await expect(field).toBeFocused();
  });

  await test.step('coming back, the screen is still there, with nothing printed to explain it', async () => {
    await page.reload();
    await expect(over).toBeVisible();
    await expect(over).toContainText('The police booked you a third time, and locked you up.');
    // The messages of the moment went to the page that was open then; what
    // the screen says comes from the server.
    expect(await terminal(page)).not.toContain('That is entry number 3 on your record');
  });

  await test.step('a new run takes the screen away, and starts on a clean terminal', async () => {
    await expect(screen(page).getByText('`help` lists the commands')).toBeVisible();
    await over.getByRole('button', { name: 'New run' }).click();
    await expect(page.getByText('New run started. Your gateway is online.')).toBeVisible();
    await expect(screen(page).getByText('> run new')).toBeVisible();
    await expect(screen(page).getByText('`help` lists the commands')).toBeHidden();
    await expect(over).toBeHidden();
    await expect(field).toBeFocused();
    await page.reload();
    await expect(page.getByTitle('Connection')).toHaveText('not connected');
    await expect(over).toBeHidden();
  });
});
