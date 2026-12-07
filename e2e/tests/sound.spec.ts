// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test, type Page } from '@playwright/test';
import { signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(10));

// The tones the game plays, by shape and pitch, as web/src/sound.ts makes them.
const KEY = 'square:2400';
const CLICK = 'square:1500';
const GOOD = 'sine:660';
const BAD = 'sawtooth:440';
const TRACE = /^triangle:/;

/** heard is every tone played since the page loaded, oldest first. */
async function heard(page: Page): Promise<string[]> {
  return await page.evaluate<string[]>('[...window.__played]');
}

/** forget clears what has been heard so far. */
async function forget(page: Page): Promise<void> {
  await page.evaluate('window.__played.length = 0');
}

// The game is heard: keys and buttons, bad news and good, and a trace coming
// closer. The sound can be turned off, and stays off.
test('the game is heard, and can be silenced', async ({ page }) => {
  // The page's sound is caught before it reaches a speaker: each tone is
  // written down by its shape and its pitch.
  await page.addInitScript(() => {
    const played: string[] = [];
    class Param {
      value = 0;
      setValueAtTime(v: number) {
        if (this.value === 0) this.value = v;
        return this;
      }
      exponentialRampToValueAtTime() {
        return this;
      }
    }
    class Node {
      connect<T>(next: T): T {
        return next;
      }
    }
    class Oscillator extends Node {
      type = 'sine';
      frequency = new Param();
      start() {
        played.push(`${this.type}:${Math.round(this.frequency.value)}`);
      }
      stop() {}
    }
    class Gain extends Node {
      gain = new Param();
    }
    class Context {
      state = 'running';
      currentTime = 0;
      destination = new Node();
      createOscillator() {
        return new Oscillator();
      }
      createGain() {
        return new Gain();
      }
      resume() {
        return Promise.resolve();
      }
    }
    Object.assign(globalThis, { AudioContext: Context, __played: played });
  });

  await signUp(page);
  const field = page.getByLabel('Command');
  const panel = page.getByRole('complementary', { name: 'Panel' });

  await test.step('keys and buttons are heard', async () => {
    await forget(page);
    await field.click();
    await page.keyboard.type('whoami');
    expect((await heard(page)).filter((t) => t === KEY).length).toBeGreaterThanOrEqual(6);
    await panel.getByRole('tab', { name: 'Map' }).click();
    expect(await heard(page)).toContain(CLICK);
    await field.fill('');
  });

  await test.step('bad news falls, good news rises, and the trace climbs', async () => {
    await panel.getByRole('tab', { name: 'Servers' }).click();
    const branch = panel.getByRole('listitem').filter({ hasText: '172.16.10.9' });
    await branch.getByRole('button', { name: 'Connect' }).click();
    await forget(page);
    await panel.getByRole('button', { name: /^Run PassBreaker/ }).click();
    // The bank starts working out where the player is: bad news.
    await expect.poll(() => heard(page)).toContain(BAD);
    // Root is won: good news.
    await expect.poll(() => heard(page), { timeout: 30_000 }).toContain(GOOD);
    // And a quarter of the way down the route, the trace is heard coming.
    await expect
      .poll(async () => (await heard(page)).some((t) => TRACE.test(t)), { timeout: 40_000 })
      .toBe(true);
    // A file on the gateway is good news too.
    await forget(page);
    await panel.getByRole('tab', { name: 'Files' }).click();
    const daybook = panel.getByRole('listitem').filter({ hasText: '/data/daybook.db' });
    await daybook.getByRole('button', { name: 'Copy to your gateway' }).click();
    await expect.poll(() => heard(page), { timeout: 30_000 }).toContain(GOOD);
    await panel.getByRole('tab', { name: 'Connection' }).click();
    await panel.getByRole('button', { name: 'Disconnect' }).click();
  });

  await test.step('turned off, the game is silent, and stays so', async () => {
    const toggle = page.getByRole('button', { name: 'sound on' });
    await toggle.click();
    await expect(page.getByRole('button', { name: 'sound off' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
    await forget(page);
    await field.click();
    await page.keyboard.type('help');
    await panel.getByRole('tab', { name: 'Map' }).click();
    expect(await heard(page)).toEqual([]);

    await page.reload();
    await expect(page.getByRole('button', { name: 'sound off' })).toBeVisible();
    await page.getByLabel('Command').click();
    await page.keyboard.type('help');
    expect(await heard(page)).toEqual([]);

    await page.getByRole('button', { name: 'sound off' }).click();
    await page.getByLabel('Command').click();
    await page.keyboard.type('x');
    await expect.poll(() => heard(page)).toContain(KEY);
  });
});
