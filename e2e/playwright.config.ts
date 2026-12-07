// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

import { existsSync } from 'node:fs';
import { defineConfig, devices } from '@playwright/test';
import { database, serverEnv } from './tests/instance';

// The test drives a whole instance: this configuration starts the real server
// against a real PostgreSQL and serves the built client to a real browser.
// Nothing is stubbed, because what the test checks is that the three fit
// together — the one thing the server's own tests cannot see.

const port = 8099;
const baseURL = `http://127.0.0.1:${port}`;

if (!database) {
  throw new Error(
    'DARKNODE_E2E_DATABASE_URL is not set. Point it at a PostgreSQL this test may write to, ' +
      'for example postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable',
  );
}
if (!existsSync(new URL('../web/dist/index.html', import.meta.url))) {
  throw new Error(
    'The client is not built. Run: npm --prefix ../web ci --ignore-scripts && npm --prefix ../web run build',
  );
}

export default defineConfig({
  testDir: 'tests',
  // Registration is slow on purpose: the browser solves a puzzle and the
  // server refuses a solution that comes back too fast.
  timeout: 90_000,
  expect: { timeout: 15_000 },
  // One instance, one world: the tests share it and run one at a time.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI
    ? [['github'], ['html', { open: 'never' }]]
    : [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    // `go run` keeps one command for the local run and for CI; Go's build
    // cache makes the second start quick.
    command: 'go run ./cmd/darknode serve',
    cwd: '..',
    url: `${baseURL}/healthz`,
    timeout: 180_000,
    reuseExistingServer: false,
    stdout: 'pipe',
    stderr: 'pipe',
    env: serverEnv(port, 'open'),
  },
});
