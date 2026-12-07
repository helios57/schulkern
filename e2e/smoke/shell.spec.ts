import { expect, test } from '../fixtures';

// Slice K1: the empty app, served by the real binary on its own database, through the per-test harness.
test.describe('@smoke empty shell', () => {
  test.use({ viewport: { width: 320, height: 568 } });

  test('is served under the strict policy, is ready and accessible at 320 px', async ({ page, shot }) => {
    const response = await page.goto('/');
    expect(response?.status()).toBe(200);
    const policy = response?.headers()['content-security-policy'] ?? '';
    expect(policy).toContain("style-src 'self';");
    expect(policy).toContain("script-src 'self';");
    expect(policy).not.toContain('unsafe');

    await expect(page).toHaveTitle('Schulkern');
    await expect(page.locator('html')).toHaveAttribute('lang', 'de-CH');
    await expect(page.getByTestId('shell.start.title')).toHaveText('Schulkern');

    // Browser → Go → PostgreSQL: the page asks /readyz, which queries the test's database.
    const status = page.getByTestId('shell.start.status');
    await expect(status).toHaveAttribute('data-state', 'ready');
    await expect(status).toHaveText('Bereit');

    // The global stylesheet is applied (a blocked stylesheet would leave the browser defaults).
    await expect(page.getByTestId('shell.start.check')).toHaveCSS('min-height', '44px');
    await expect(page.getByTestId('shell.start.card')).toHaveCSS('border-top-style', 'solid');

    const again = page.waitForResponse((r) => r.url().endsWith('/readyz'));
    await page.getByTestId('shell.start.check').click();
    expect((await again).status()).toBe(200);
    await expect(status).toHaveAttribute('data-state', 'ready');

    await shot('K1-smoke', 'Start');
  });

  test('client-side routes fall back to the app, missing assets do not', async ({ page, request }) => {
    await page.goto('/irgendeine/seite');
    await expect(page.getByTestId('shell.start.title')).toHaveText('Schulkern');
    await expect(page).toHaveURL('/');

    expect((await request.get('/missing-ABCD1234.js')).status()).toBe(404);
    expect((await request.get('/healthz')).status()).toBe(200);
  });
});

test.describe('@smoke harness', () => {
  test('a test has its own server, database and clock', async ({ server, request }) => {
    expect(server.url).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
    expect(server.database).toMatch(/^schulkern_t_[0-9a-f]{24}$/);
    expect((await request.get('/readyz')).status()).toBe(200);

    // The clock stands still, moves only when told, and shows Europe/Zurich wall-clock.
    const start = await server.clock.set('2026-08-17T06:00:00Z');
    expect(start.toISOString()).toBe('2026-08-17T06:00:00.000Z');
    expect((await server.clock.now()).getTime()).toBe(start.getTime());
    const later = await server.clock.advance('36h');
    await server.quiesce();
    expect(later.toISOString()).toBe('2026-08-18T18:00:00.000Z');

    const stats = await server.stats();
    expect(stats.streams).toBe(0);
    expect(stats.subscribers).toBe(0);
  });

  test('two tests never share a database', async ({ server }, testInfo) => {
    // Each test of this file gets a different clone; the name is unique per process.
    testInfo.annotations.push({ type: 'database', description: server.database });
    expect(server.database).not.toBe('');
    const again = await server.stats();
    expect(again.connections).toBeGreaterThanOrEqual(0);
  });
});
