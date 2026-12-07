// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

// How a test server is started. The configuration starts the one every test
// shares; a test that needs an instance of another kind starts its own, with
// the same settings apart from what it is there to try.

/** database is the PostgreSQL every test server writes to. */
export const database = process.env.DARKNODE_E2E_DATABASE_URL ?? '';

/** serverEnv is what a test server is started with. */
export function serverEnv(port: number, registration: 'open' | 'invite'): Record<string, string> {
  return {
    DARKNODE_LISTEN: `127.0.0.1:${port}`,
    DARKNODE_DATABASE_URL: database,
    // A test secret, and only ever that: a real instance makes its own and
    // keeps it in a file. This one is in the repository on purpose, so that
    // nobody is tempted to reuse a real one here.
    DARKNODE_SECRET: 'darknode-end-to-end-test-secret-not-for-real-use',
    DARKNODE_COOKIE_SECURE: 'false',
    DARKNODE_WEB_DIR: 'web/dist',
    DARKNODE_REGISTRATION: registration,
    // The browser and the server share one machine, so every test would come
    // from one address and share its limits: three new accounts an hour. The
    // test server believes a forwarded address from the loopback, and each
    // file of tests names a network of its own with ownNetwork.
    DARKNODE_TRUSTED_PROXIES: '127.0.0.1/32',
    // The puzzle stays real, at a difficulty a browser clears in a moment.
    DARKNODE_POW_BITS: '12',
    DARKNODE_LOG_LEVEL: 'info',
  };
}

/**
 * ownNetwork is what a file of tests passes to test.use so that its requests
 * come from an address of their own, in the range set aside for tests of
 * networks (198.18.0.0/15), and its sign-ups count against no other file's.
 */
export function ownNetwork(n: number): { extraHTTPHeaders: Record<string, string> } {
  return { extraHTTPHeaders: { 'X-Forwarded-For': `198.18.0.${n}` } };
}
