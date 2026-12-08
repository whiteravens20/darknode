// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { expect, test } from '@playwright/test';
import { command, screen, signUp } from './helpers';
import { ownNetwork } from './instance';

test.use(ownNetwork(15));

// During a run the panels take the left of the screen, and the map and the
// terminal share the right. The borders between them are dragged with the
// mouse or moved with the arrow keys, stop before a part gets too small, and
// are where they were left after a reload.
test('the borders between the panels, the map and the terminal move, and stay', async ({
  page,
}) => {
  await signUp(page);
  const field = page.getByLabel('Command');
  const panel = page.getByRole('complementary', { name: 'Panel' });
  const pane = page.getByRole('region', { name: 'Map' });
  const across = page.getByRole('separator', { name: 'Border between the panels and the map' });
  const down = page.getByRole('separator', { name: 'Border between the map and the terminal' });

  await test.step('dragged with the mouse, a border follows it and selects nothing on the way', async () => {
    const before = (await panel.boundingBox())?.width ?? 0;
    const at = await across.boundingBox();
    expect(at).toBeTruthy();
    if (!at) return;
    // Across the text of the panel, which a drag of anything else would select.
    await page.mouse.move(at.x + at.width / 2, at.y + 200);
    await page.mouse.down();
    await page.mouse.move(at.x - 120, at.y + 220, { steps: 6 });
    await page.mouse.up();
    const after = (await panel.boundingBox())?.width ?? 0;
    expect(after).toBeLessThan(before - 100);
    expect(after).toBeGreaterThan(before - 140);
    expect(await page.evaluate<string>('String(window.getSelection())')).toBe('');
    // Let go, it gives the keyboard back to the command line.
    await expect(field).toBeFocused();
  });

  await test.step('moved with the arrow keys, a border keeps the keyboard', async () => {
    const before = (await pane.boundingBox())?.height ?? 0;
    await down.focus();
    const share = Number(await down.getAttribute('aria-valuenow'));
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expect(down).toHaveAttribute('aria-valuenow', String(share + 4));
    expect((await pane.boundingBox())?.height ?? 0).toBeGreaterThan(before);
    await expect(down).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(down).toHaveAttribute('aria-valuenow', String(share + 2));
  });

  await test.step('a border stops before a part gets too small', async () => {
    await down.focus();
    for (let i = 0; i < 20; i++) await page.keyboard.press('ArrowDown');
    await expect(down).toHaveAttribute('aria-valuenow', '70');
    await expect(field).toBeInViewport();
    await across.focus();
    for (let i = 0; i < 20; i++) await page.keyboard.press('ArrowLeft');
    await expect(across).toHaveAttribute('aria-valuenow', '30');
    await expect(panel.getByRole('tab', { name: 'Connection' })).toBeInViewport();
  });

  await test.step('lines printed scroll the terminal alone', async () => {
    // The terminal is at its smallest here, so its lines run over at once.
    const top = await pane.boundingBox();
    for (let i = 0; i < 3; i++) await command(page, 'help');
    await command(page, 'whoami');
    await expect(screen(page).getByText('> whoami').last()).toBeInViewport();
    expect(await pane.boundingBox()).toEqual(top);
    expect((await page.getByRole('banner').boundingBox())?.y).toBe(0);
  });

  await test.step('after a reload the borders are where they were left', async () => {
    // Somewhere neither border starts from.
    await across.focus();
    for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight');
    await down.focus();
    for (let i = 0; i < 7; i++) await page.keyboard.press('ArrowUp');
    const width = (await panel.boundingBox())?.width ?? 0;
    const height = (await pane.boundingBox())?.height ?? 0;
    await page.reload();
    await expect(across).toHaveAttribute('aria-valuenow', '36');
    await expect(down).toHaveAttribute('aria-valuenow', '56');
    expect(Math.abs(((await panel.boundingBox())?.width ?? 0) - width)).toBeLessThan(2);
    expect(Math.abs(((await pane.boundingBox())?.height ?? 0) - height)).toBeLessThan(2);
  });

  await test.step('a border stored beyond its limits comes back at the nearest one', async () => {
    await page.evaluate(
      "localStorage.setItem('darknode.layout.side', '0.95'); localStorage.setItem('darknode.layout.map', '0.01')",
    );
    await page.reload();
    await expect(across).toHaveAttribute('aria-valuenow', '60');
    await expect(down).toHaveAttribute('aria-valuenow', '25');
  });

  await test.step('on a narrow screen the bar shortens the connection, and only that', async () => {
    await command(page, 'connect 10.0.0.2');
    await expect(page.getByTitle('Connection')).toHaveText(/^on DarkNode Handbook/);
    await page.setViewportSize({ width: 1000, height: 720 });
    // The chips whose text the bar has cut short, by their titles.
    const cut = await page.evaluate<string[]>(
      "[...document.querySelectorAll('header [title]')].filter((chip) => { const text = chip.querySelector('.truncate'); return text !== null && text.scrollWidth > text.clientWidth; }).map((chip) => chip.title)",
    );
    expect(cut).toEqual(['Connection']);
  });
});
