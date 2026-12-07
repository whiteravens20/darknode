// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { execFileSync, spawn } from 'node:child_process';
import type { ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test } from '@playwright/test';
import { agentName, password } from './helpers';
import { serverEnv } from './instance';

// An instance that signs players up by invite takes the invite in place of
// the puzzle an open one asks for, and hands no puzzle out. The page asked for
// one anyway, so nobody could sign up on such an instance in a browser.
//
// The instance is started here, for this file only, and stopped after it. A
// second server running beside the shared one through every test would walk
// the other tests' investigations too: both read the one database.

const port = 8098;
const root = fileURLToPath(new URL('../..', import.meta.url));
let dir = '';
let server: ChildProcess | undefined;

const env = (): NodeJS.ProcessEnv => ({ ...process.env, ...serverEnv(port, 'invite') });
const binary = (): string => join(dir, 'darknode');

test.beforeAll(async () => {
  dir = mkdtempSync(join(tmpdir(), 'darknode-e2e-'));
  execFileSync('go', ['build', '-o', binary(), './cmd/darknode'], { cwd: root, stdio: 'inherit' });
  server = spawn(binary(), ['serve'], {
    cwd: root,
    env: env(),
    stdio: ['ignore', 'ignore', 'inherit'],
  });
  const deadline = Date.now() + 60_000;
  for (;;) {
    try {
      if ((await fetch(`http://127.0.0.1:${port}/healthz`)).ok) return;
    } catch {
      // not listening yet
    }
    if (Date.now() > deadline) throw new Error('the invite-only instance did not start');
    await new Promise((done) => setTimeout(done, 250));
  }
});

test.afterAll(() => {
  server?.kill();
  if (dir) rmSync(dir, { recursive: true, force: true });
});

test.use({ baseURL: `http://127.0.0.1:${port}` });

test('an agent signs up with an invite on an invite-only instance', async ({ page }) => {
  // An invite made the way an operator makes one.
  const made = execFileSync(binary(), ['invite'], { cwd: root, env: env() }).toString();
  const invite = /\w{4}-\w{4}-\w{4}/.exec(made)?.[0] ?? '';
  expect(invite, 'the operator command prints an invite').not.toBe('');

  const agent = agentName();
  await page.goto('/');
  await page.getByRole('button', { name: 'New agent' }).click();
  await page.getByLabel('Agent name').fill(agent);
  await page.getByLabel('New password').fill(password);
  await page.getByLabel('Invite code').fill(invite);
  await page.locator('form').getByRole('button', { name: 'Create the account' }).click();

  await expect(page.getByRole('heading', { name: 'Your recovery codes' })).toBeVisible();
  await page.getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Start playing' }).click();
  await expect(page.getByText(agent, { exact: true })).toBeVisible();
});
