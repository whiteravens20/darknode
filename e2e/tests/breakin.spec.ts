// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(16));

// The Connection tab draws the way in as blocks, from the gateway through the
// relays of the route to the target with its layers in it. A layer's block is
// the button that sets its program to work; it shows the program at work, and
// is lit once the layer is open, when the target says root. The links of the
// route are lit once the connection is up. Below it, each program at work has
// an animation of its own — PassBreaker's letters jump into place — unless
// the player asked for less motion: then it is a bar.
test('the way in is drawn as blocks, and a layer is opened from its block', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const way = panel.getByRole('group', { name: 'The way in' });
  const target = way.getByRole('region', { name: 'Meridian Savings, Branch Terminal' });
  const password = target.getByRole('listitem').filter({ hasText: 'password' });

  await test.step('the gateway, the relay and the target are blocks on the way', async () => {
    await command(page, 'bounce add 10.0.0.1');
    await command(page, 'connect 172.16.10.9');
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await expect(way.getByRole('img', { name: 'Gateway: your gateway' })).toBeVisible();
    await expect(way.getByRole('img', { name: 'DarkNode Practice Machine: relay' })).toBeVisible();
    await expect(target).toContainText('connected, no root', { timeout: 15_000 });
    // From the gateway to the relay, and from the relay to the target.
    await expect(way.locator('[data-link="open"]')).toHaveCount(2);
  });

  await test.step("a layer's block sets its program to work", async () => {
    await password.getByRole('button', { name: 'Run PassBreaker v1' }).click();
    await expect(screen(page).getByText('> run pass_breaker')).toBeVisible();
    await expect(password).toContainText('PassBreaker at work');
    // While it works the block is no button: asked once, before the program
    // is done and the layer opens.
    expect(await password.getByRole('button').count()).toBe(0);
  });

  await test.step("PassBreaker's letters jump, and the ones ahead are empty", async () => {
    const letters = panel.getByRole('progressbar', { name: 'PassBreaker progress' });
    // The letters seen, grouped by how many there were: within a group only
    // the one being worked on can have changed.
    const seen = new Map<number, Set<string>>();
    for (let i = 0; i < 8; i++) {
      const text = (await letters.innerText()).replace(/\s/g, '');
      // The letters found and the one being worked on, never all twelve
      // while it works: the ones ahead are empty.
      expect(text.length).toBeGreaterThan(0);
      expect(text.length).toBeLessThan(12);
      seen.set(text.length, (seen.get(text.length) ?? new Set()).add(text));
      await page.waitForTimeout(100);
    }
    expect(
      [...seen.values()].some((texts) => texts.size > 1),
      'the letter being worked on jumps',
    ).toBe(true);
  });

  await test.step('an open layer is lit, and the target says root', async () => {
    await expect(password).toContainText('open', { timeout: 30_000 });
    await expect(target).toContainText('root');
    await expect(target).not.toContainText('no root');
  });

  await test.step('with less motion asked for, a program at work is a plain bar', async () => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await command(page, 'log wipe');
    const wiper = panel.getByRole('progressbar', { name: 'LogWiper progress' });
    await expect(wiper).toBeVisible();
    expect(await wiper.innerText()).toBe('');
  });
});
