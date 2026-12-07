import { expect, test } from '../fixtures';
import { mailFor } from '../fixtures/mail';

// Slice K1: the empty app, served by the real binary on its own database, through the per-test harness.
test.describe('@smoke empty shell', () => {
  test.use({ viewport: { width: 320, height: 568 } });

  test('is served under the strict policy, is ready and accessible at 320 px', async ({ page, shot, server }) => {
    const response = await page.goto('/');
    expect(response?.status()).toBe(200);
    const policy = response?.headers()['content-security-policy'] ?? '';
    expect(policy).toContain("style-src 'self';");
    expect(policy).toContain("script-src 'self';");
    expect(policy).not.toContain('unsafe');
    // Sockets only to the installation's own origin (SCHULKERN_BASE_URL), never to any wss: host.
    expect(policy).toContain(`connect-src 'self' ws://${new URL(server.url).host};`);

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

    // The policy lets the page open a socket to its own origin. Nothing upgrades yet (the NgGoRPC
    // endpoint arrives in slice K3), so the server refuses; what counts is that the policy does not.
    const socket = await page.evaluate(
      () =>
        new Promise<string>((resolve) => {
          document.addEventListener('securitypolicyviolation', (event) =>
            resolve(`blocked by ${event.effectiveDirective}`),
          );
          const ws = new WebSocket(`ws://${location.host}/rpc`);
          ws.onopen = () => resolve('open');
          ws.onclose = () => resolve('refused by the server');
        }),
    );
    expect(socket).toBe('refused by the server');

    await shot('K1-smoke', 'Start');
  });

  test('the policy blocks a socket to another host', async ({ context, server }) => {
    // Not the watched `page` fixture: this test provokes the violation that fixture forbids.
    const page = await context.newPage();
    await page.goto(server.url);
    const blocked = await page.evaluate(
      () =>
        new Promise<string>((resolve) => {
          document.addEventListener('securitypolicyviolation', (event) =>
            resolve(`${event.effectiveDirective} blocked ${event.blockedURI}`),
          );
          try {
            const ws = new WebSocket('wss://elsewhere.example.test/rpc');
            ws.onopen = () => resolve('open');
          } catch {
            // the event above reports it
          }
        }),
    );
    expect(blocked).toMatch(/^connect-src blocked wss:\/\/elsewhere\.example\.test/);
  });

  test('client-side routes fall back to the app, missing assets do not', async ({ page, request }) => {
    await page.goto('/irgendeine/seite');
    await expect(page.getByTestId('shell.start.title')).toHaveText('Schulkern');
    await expect(page).toHaveURL('/');

    expect((await request.get('/missing-ABCD1234.js')).status()).toBe(404);
    expect((await request.get('/.gitkeep')).status()).toBe(404);
    expect((await request.get('/healthz')).status()).toBe(200);
  });

  test('index.html is revalidated, fingerprinted assets are immutable', async ({ request }) => {
    const index = await request.get('/');
    const etag = index.headers()['etag'] ?? '';
    expect(etag).toMatch(/^"[0-9a-f]{24}(-gz)?"$/);
    expect(index.headers()['cache-control']).toBe('no-cache');
    const again = await request.get('/', { headers: { 'If-None-Match': etag } });
    expect(again.status()).toBe(304);

    // Every script and stylesheet of the build is fingerprinted, the lazy chunks included.
    const html = await index.text();
    const assets = [...html.matchAll(/(?:src|href)="([^"]+\.(?:js|css))"/g)].map((m) => m[1]!);
    expect(assets.length).toBeGreaterThan(1);
    const main = await (await request.get('/' + assets.find((a) => a.startsWith('main-'))!)).text();
    const lazy = [...main.matchAll(/["'`]\.\/(chunk-[\w-]+\.js)["'`]/g)].map((m) => m[1]!);
    expect(lazy.length, 'the lazy dictionary chunks named in main').toBeGreaterThan(0);
    for (const asset of [...assets, ...lazy]) {
      const response = await request.get('/' + asset);
      expect(response.status(), asset).toBe(200);
      expect(response.headers()['cache-control'], asset).toBe('public, max-age=31536000, immutable');
    }
  });

  // FRONTEND-AND-UX §3: the five defaults of the school theme sit in @layer sk-defaults, so an
  // unlayered rule (GET /theme.css from slice K2) wins wherever it is linked.
  test('the school theme wins over the defaults whatever the order', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByTestId('shell.start.title')).toBeVisible();
    const primary = () =>
      page.evaluate(() => {
        const probe = document.createElement('i');
        probe.style.color = 'var(--sk-primary)';
        document.body.append(probe);
        const colour = getComputedStyle(probe).color;
        probe.remove();
        return colour;
      });
    expect(await primary()).toBe('oklch(0.5 0.11 220)');

    // As the very first rule of the app's stylesheet: earlier than every default. Without the layer
    // the defaults that follow would win.
    await page.evaluate(() => document.styleSheets[0]!.insertRule(':root{--sk-h:10}', 0));
    expect(await primary()).toBe('oklch(0.5 0.11 10)');

    // And as a later stylesheet.
    await page.evaluate(() => {
      document.styleSheets[0]!.deleteRule(0);
      const later = new CSSStyleSheet();
      later.replaceSync(':root{--sk-h:140}');
      document.adoptedStyleSheets = [later];
    });
    expect(await primary()).toBe('oklch(0.5 0.11 140)');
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

  test('two servers never share a database or a clock', async ({ server, launch, request }) => {
    const second = await launch();
    expect(second.database).toMatch(/^schulkern_t_[0-9a-f]{24}$/);
    expect(second.database).not.toBe(server.database);
    expect(second.url).not.toBe(server.url);
    expect((await request.get(second.url + '/readyz')).status()).toBe(200);

    await server.clock.set('2026-08-17T06:00:00Z');
    await second.clock.set('2027-01-04T07:00:00Z');
    expect((await server.clock.now()).toISOString()).toBe('2026-08-17T06:00:00.000Z');
    expect((await second.clock.now()).toISOString()).toBe('2027-01-04T07:00:00.000Z');
  });

  test('a test reads only the mail of its own addresses and never clears the inbox', async ({ mail, launch }) => {
    const mailpit = process.env['SCHULKERN_TEST_MAILPIT_URL'];
    expect(mailpit, 'SCHULKERN_TEST_MAILPIT_URL').toBeTruthy();
    // No part of the app sends mail before slice K2, so the test hands two messages to Mailpit
    // itself: one to an address of this test, one to an address of another server's test.
    const other = mailFor((await launch()).database);
    const mine = mail.address('nora.keller');
    const theirs = other.address('nora.keller');
    expect(mine).toMatch(/^nora\.keller\+schulkern_t_[0-9a-f]{24}@demo\.schulkern\.test$/);
    expect(theirs).not.toBe(mine);
    expect(await mail.to(mine)).toEqual([]);

    for (const [recipient, subject] of [
      [mine, 'Ihr Anmeldelink'],
      [theirs, 'Der Link der anderen'],
    ] as const) {
      const sent = await fetch(mailpit + '/api/v1/send', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          From: { Email: 'schule@demo.schulkern.test', Name: 'Spiel-Schule' },
          To: [{ Email: recipient }],
          Subject: subject,
          Text: `Guten Tag\n${subject}`,
        }),
      });
      expect(sent.status, await sent.text()).toBe(200);
    }

    await expect.poll(async () => (await mail.to(mine)).map((m) => m.subject)).toEqual(['Ihr Anmeldelink']);
    const [message] = await mail.to(mine);
    expect(message).toMatchObject({ from: 'schule@demo.schulkern.test', to: [mine] });
    expect(message!.text).toContain('Guten Tag');

    // The other test's mail is still there (nobody clears the shared inbox) and out of this test's reach.
    expect((await other.to(theirs)).map((m) => m.subject)).toEqual(['Der Link der anderen']);
    await expect(mail.to(theirs)).rejects.toThrow('not an address of this test');
    await expect(mail.to('nora.keller@demo.schulkern.test')).rejects.toThrow('not an address of this test');
  });
});
