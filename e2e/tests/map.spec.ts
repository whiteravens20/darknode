// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(9));

// The world map stands above the terminal, beside the panels, and shows the
// servers the run knows where the world puts them, the route the next
// connection takes, and the connection once it is up. A server is picked on
// the map, with the mouse or the keyboard, and dealt with like one in the list.
test('the map shows the known servers, the route and the connection', async ({ page }) => {
  await signUp(page);
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const pane = page.getByRole('region', { name: 'Map' });
  const map = pane.getByRole('group', { name: 'World map' });

  await test.step('the map stands beside the panels, above the terminal', async () => {
    const left = await panel.boundingBox();
    const top = await pane.boundingBox();
    const bottom = await screen(page).boundingBox();
    expect(left && top && bottom).toBeTruthy();
    if (!left || !top || !bottom) return;
    expect(left.x + left.width).toBeLessThanOrEqual(top.x);
    expect(top.y + top.height).toBeLessThanOrEqual(bottom.y);
    expect(Math.abs(top.x - bottom.x)).toBeLessThan(1);
  });

  await test.step('the map holds the addresses a new agent has, and nothing else', async () => {
    await expect(map.getByRole('button')).toHaveCount(5);
  });

  await test.step('a public service is drawn as one, and is offered as no relay', async () => {
    const handbook = map.getByRole('button', {
      name: /^DarkNode Handbook, 10\.0\.0\.2, .*public service/,
    });
    await expect(handbook).toBeVisible();
    await expect(pane).toContainText('public service');
    await handbook.click();
    const card = pane.getByRole('region', { name: 'DarkNode Handbook', exact: true });
    await expect(card).toContainText('public service');
    await expect(card.getByRole('button', { name: 'Connect' })).toBeVisible();
    await expect(card.getByRole('button', { name: 'Add to the route' })).toHaveCount(0);
    await handbook.click();
    await expect(card).toBeHidden();
  });

  await test.step('a server is named with the pointer on it, and only then', async () => {
    const name = map.getByText('InterNIC Registry', { exact: true });
    await expect(name).toBeHidden();
    await map.getByRole('button', { name: /^InterNIC Registry, / }).hover();
    await expect(name).toBeVisible();
    // Written large enough to read, however small the map is drawn: the size
    // of its letters on the screen, the map's scale counted in.
    const letters = await page.evaluate<number>(
      "(() => { const t = [...document.querySelectorAll('svg text')].find((e) => e.textContent === 'InterNIC Registry'); return parseFloat(getComputedStyle(t).fontSize) * t.getScreenCTM().a; })()",
    );
    expect(letters).toBeGreaterThanOrEqual(11);
    await expect(map.getByText('Gateway', { exact: true })).toBeVisible();
    await page.mouse.move(0, 0);
    await expect(name).toBeHidden();
  });

  await test.step('a server picked on the map is added to the route', async () => {
    await map.getByRole('button', { name: /^DarkNode Practice Machine, 10\.0\.0\.1,/ }).click();
    await pane.getByRole('button', { name: 'Add to the route' }).click();
    await expect(screen(page).getByText('> bounce add 10.0.0.1')).toBeVisible();
    await expect(
      map.getByRole('button', { name: /^DarkNode Practice Machine, .*on your route/ }),
    ).toBeVisible();
    await expect(pane).toContainText('your gateway → DarkNode Practice Machine →');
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
    // Picked from the keyboard, the server keeps it, and the next one is a
    // press of Tab away.
    await expect(register).toBeFocused();
    await branch.focus();
    await page.keyboard.press('Enter');
    await expect(branch).toHaveAttribute('aria-pressed', 'true');
  });

  await test.step('the card of a picked server covers no other server', async () => {
    const nodes = map.getByRole('button');
    const centre = async (target: typeof map) => {
      const box = await target.boundingBox();
      return box ? { x: box.x + box.width / 2, y: box.y + box.height / 2 } : null;
    };
    for (let i = 0; i < (await nodes.count()); i++) {
      const node = nodes.nth(i);
      const name =
        /^(.*), \d+\.\d+\.\d+\.\d+,/.exec((await node.getAttribute('aria-label')) ?? '')?.[1] ?? '';
      expect(name).not.toBe('');
      if ((await node.getAttribute('aria-pressed')) !== 'true') await node.click();
      const card = await pane.getByRole('region', { name, exact: true }).boundingBox();
      expect(card).toBeTruthy();
      if (!card) return;
      const others = [];
      for (let j = 0; j < (await nodes.count()); j++) if (j !== i) others.push(nodes.nth(j));
      for (const other of others) {
        const at = await centre(other);
        const inside =
          at !== null &&
          at.x > card.x &&
          at.x < card.x + card.width &&
          at.y > card.y &&
          at.y < card.y + card.height;
        expect(inside, `the card of ${name} covers ${await other.getAttribute('aria-label')}`).toBe(
          false,
        );
      }
    }
  });

  await test.step('the card goes away with a click on the empty map, its button, or Esc', async () => {
    const register = map.getByRole('button', { name: /^InterNIC Registry, / });
    const card = pane.getByRole('region', { name: 'InterNIC Registry', exact: true });
    const pick = async () => {
      if ((await register.getAttribute('aria-pressed')) !== 'true') await register.click();
      await expect(card).toBeVisible();
    };
    await pick();
    // A corner of the map the card is not in.
    const drawing = await map.boundingBox();
    const box = await card.boundingBox();
    if (!drawing || !box) throw new Error('the map or the card is not on the screen');
    const corner =
      box.x > drawing.x + 20 || box.y > drawing.y + 20
        ? { x: 4, y: 4 }
        : { x: drawing.width - 4, y: drawing.height - 4 };
    await map.click({ position: corner });
    await expect(card).toBeHidden();
    await expect(register).toHaveAttribute('aria-pressed', 'false');
    await pick();
    await card.getByRole('button', { name: 'Close' }).click();
    await expect(card).toBeHidden();
    await pick();
    await card.getByRole('button', { name: 'Probe' }).focus();
    await page.keyboard.press('Escape');
    await expect(card).toBeHidden();
  });

  await test.step('a click on the map that sends nothing gives the keyboard back', async () => {
    const field = page.getByLabel('Command');
    await expect(field).not.toBeFocused();
    await pane.getByRole('heading', { name: 'Map' }).click();
    await expect(field).toBeFocused();
  });

  await test.step('connecting from the map shows the connection, and the map draws it', async () => {
    await panel.getByRole('tab', { name: 'Bank' }).click();
    await map.getByRole('button', { name: /^Meridian Savings, Branch Terminal, / }).click();
    await pane.getByRole('button', { name: 'Connect' }).click();
    await expect(screen(page).getByText('> connect 172.16.10.9')).toBeVisible();
    // The connection's tab comes up from wherever the panels were, as the
    // next click is there.
    await expect(panel.getByRole('tab', { name: 'Connection' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(
      map.getByRole('button', { name: /^Meridian Savings, Branch Terminal, .*connected/ }),
    ).toBeVisible();
  });
});
