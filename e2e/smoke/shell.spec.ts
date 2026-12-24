import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures';
import { mailFor } from '../fixtures/mail';
import { seed } from '../fixtures/seed';

// The app as a visitor meets it (the login page, slice K2), served by the real binary on its own
// database, through the per-test harness of slice K1.
test.describe('@smoke shell', () => {
  test.use({ viewport: { width: 320, height: 568 } });

  test('is served under the strict policy, is ready and accessible at 320 px', async ({ page, shot, server }) => {
    // Nobody is signed in: the start route leads to the login page.
    const response = await page.goto('/');
    expect(response?.status()).toBe(200);
    await expect(page).toHaveURL('/login');
    const policy = response?.headers()['content-security-policy'] ?? '';
    expect(policy).toContain("style-src 'self';");
    expect(policy).toContain("script-src 'self';");
    expect(policy).not.toContain('unsafe');
    // Sockets only to the installation's own origin (SCHULKERN_BASE_URL), never to any wss: host.
    expect(policy).toContain(`connect-src 'self' ws://${new URL(server.url).host};`);

    await expect(page).toHaveTitle('Schulkern');
    await expect(page.locator('html')).toHaveAttribute('lang', 'de-CH');
    // Browser → Go → PostgreSQL: the page shows the school's name, which the server reads from the
    // test's database (GET /school.json).
    await expect(page.getByTestId('auth.login.school')).toHaveText(seed.school.name);

    // The global stylesheet is applied (a blocked stylesheet would leave the browser defaults),
    // and so is the self-hosted font (the policy allows fonts from this origin only).
    await expect(page.getByTestId('auth.login.send')).toHaveCSS('min-height', '44px');
    await expect(page.getByTestId('auth.login.email')).toHaveCSS('border-top-style', 'solid');
    await expect(page.getByTestId('auth.login.email')).toHaveCSS('font-size', '16px');
    await expect
      .poll(() =>
        page.evaluate(() => [...document.fonts].filter((font) => font.status === 'loaded').map((font) => font.family)),
      )
      .toEqual(['Inter']);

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

    await shot('K1-smoke', 'Login');
  });

  // Opens a socket to another host and returns what the page's policy made of it.
  const socketElsewhere = (page: Page) =>
    page.evaluate(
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
  const ELSEWHERE = /elsewhere\.example\.test/;

  test('the policy blocks a socket to another host, and the watcher fails the test for it', async ({ page, watch }) => {
    await page.goto('/');
    expect(await socketElsewhere(page)).toMatch(/^connect-src blocked wss:\/\/elsewhere\.example\.test/);

    // The watcher has the violation, and the check that ends every test fails on it ...
    await expect.poll(() => watch.seen().map((problem) => problem.kind)).toContain('csp');
    expect(() => watch.check()).toThrow(/a page reported CSP violations[^]*elsewhere\.example\.test/);
    // ... so this test, which provoked it, declares it. Nothing else was reported.
    watch.provoke(ELSEWHERE);
    expect(watch.seen()).toEqual([]);
    expect(watch.provoked().length).toBeGreaterThan(0);
    expect(() => watch.check()).not.toThrow();
  });

  // AGENTS.md §6.3 "live": the second person of a step looks at a page in a browser context of
  // their own. That page is watched like the test's own one.
  test('a CSP violation or an uncaught error in a further browser context fails the test', async ({
    page,
    newPage,
    watch,
  }) => {
    await page.goto('/');
    const other = await newPage();
    expect(other.context()).not.toBe(page.context());
    await other.goto('/');
    await expect(other.getByTestId('auth.login.school')).toHaveText(seed.school.name);
    expect(watch.seen()).toEqual([]);

    expect(await socketElsewhere(other)).toMatch(/^connect-src blocked wss:\/\/elsewhere\.example\.test/);
    await expect.poll(() => watch.seen().map((problem) => problem.kind)).toContain('csp');
    expect(() => watch.check()).toThrow(ELSEWHERE);
    watch.provoke(ELSEWHERE);
    expect(() => watch.check()).not.toThrow();

    // An error nobody catches, in a third context: a click handler that throws. Angular's global
    // listener takes it away from the browser and prints it; the watcher reads that.
    const third = await newPage();
    await third.goto('/');
    const title = third.getByTestId('auth.login.school');
    await title.evaluate((element) =>
      element.addEventListener('click', () => {
        throw new Error('planted by the smoke test');
      }),
    );
    await title.click();
    await expect.poll(() => watch.seen().map((problem) => problem.kind)).toEqual(['error']);
    expect(() => watch.check()).toThrow(/error: .*planted by the smoke test/);
    watch.provoke(/planted by the smoke test/);
    expect(watch.seen()).toEqual([]);
  });

  // A step with two tabs of one person (signed out in one tab, the other follows): newTab() opens
  // a further page in the test's own browser context. It shares the storage of the first, is
  // watched like it and can be handed to shot().
  test('a second tab shares the storage of the first, is watched and can be shot', async ({
    page,
    newTab,
    shot,
    watch,
  }) => {
    await page.goto('/');
    await page.evaluate(() => sessionStorage.setItem('smoke', 'only this tab'));
    await page.evaluate(() => localStorage.setItem('smoke', 'every tab of this person'));

    const tab = await newTab();
    expect(tab).not.toBe(page);
    expect(tab.context()).toBe(page.context());
    await tab.goto('/');
    await expect(tab.getByTestId('auth.login.school')).toHaveText(seed.school.name);
    expect(await tab.evaluate(() => localStorage.getItem('smoke'))).toBe('every tab of this person');
    expect(await tab.evaluate(() => sessionStorage.getItem('smoke'))).toBeNull();
    await shot('K1-smoke-tab', 'Login', tab);
    expect(watch.seen()).toEqual([]);

    expect(await socketElsewhere(tab)).toMatch(/^connect-src blocked wss:\/\/elsewhere\.example\.test/);
    await expect.poll(() => watch.seen().map((problem) => problem.kind)).toContain('csp');
    expect(() => watch.check()).toThrow(ELSEWHERE);
    watch.provoke(ELSEWHERE);
    expect(() => watch.check()).not.toThrow();
  });

  test('client-side routes fall back to the app, missing assets do not', async ({ page, request }) => {
    await page.goto('/irgendeine/seite');
    await expect(page.getByTestId('auth.login.school')).toHaveText(seed.school.name);
    await expect(page).toHaveURL('/login');

    // A route may hold a dot (a person's short name); only a missing asset is a 404.
    const dotted = await request.get('/people/nora.keller');
    expect(dotted.status()).toBe(200);
    expect(dotted.headers()['content-type']).toBe('text/html; charset=utf-8');

    expect((await request.get('/missing-ABCD1234.js')).status()).toBe(404);
    expect((await request.get('/.fingerprinted')).status()).toBe(404);
    expect((await request.get('/.gitkeep')).status()).toBe(404);
    expect((await request.get('/healthz')).status()).toBe(200);
  });

  test('index.html is revalidated, fingerprinted assets are immutable', async ({ request }) => {
    const index = await request.get('/');
    const etag = index.headers()['etag'] ?? '';
    expect(etag).toMatch(/^"[0-9a-f]{24}(-gzip|-br)?"$/);
    expect(index.headers()['cache-control']).toBe('no-cache');
    const again = await request.get('/', { headers: { 'If-None-Match': etag } });
    expect(again.status()).toBe(304);

    const html = await index.text();
    const linked = [...html.matchAll(/(?:src|href)="([^"]+\.(?:js|css))"/g)].map((m) => m[1]!);

    // The school theme is no file of the build: the server writes it (GET /theme.css). It is
    // revalidated like index.html, so a changed theme shows at the next load.
    expect(linked).toContain('theme.css');
    const theme = await request.get('/theme.css');
    expect(theme.headers()['content-type']).toBe('text/css; charset=utf-8');
    expect(theme.headers()['cache-control']).toBe('no-cache');
    expect(await theme.text()).toContain(':root{--sk-h:220;--sk-c:.11;--sk-ah:70;--sk-r:10px;--sk-font:');
    const unchanged = await request.get('/theme.css', { headers: { 'If-None-Match': theme.headers()['etag'] ?? '' } });
    expect(unchanged.status()).toBe(304);

    // The boot script (public/boot.js: the appearance before the first paint, slice 1C.2) is no
    // file the build fingerprints: index.html names it by its plain name, so it is revalidated too.
    expect(linked).toContain('boot.js');
    const boot = await request.get('/boot.js');
    expect(boot.headers()['cache-control']).toBe('no-cache');
    expect(boot.headers()['etag']).toMatch(/^"[0-9a-f]{24}(-gzip|-br)?"$/);

    // Every other script and stylesheet of the build is fingerprinted, the lazy chunks and the font included.
    const assets = linked.filter((asset) => asset !== 'theme.css' && asset !== 'boot.js');
    expect(assets.length).toBeGreaterThan(1);
    const main = await (await request.get('/' + assets.find((a) => a.startsWith('main-'))!)).text();
    const lazy = [...main.matchAll(/["'`]\.\/(chunk-[\w-]+\.js)["'`]/g)].map((m) => m[1]!);
    expect(lazy.length, 'the lazy dictionary chunks named in main').toBeGreaterThan(0);
    const styles = await (await request.get('/' + assets.find((a) => a.startsWith('styles-'))!)).text();
    const fonts = [...styles.matchAll(/url\(["']?(?:\.\/)?(media\/[\w.-]+\.woff2)["']?\)/g)].map((m) => m[1]!);
    expect(fonts, 'the self-hosted fonts named in the stylesheet: Inter and Atkinson').toHaveLength(2);
    // FRONTEND-AND-UX §3: font subsets of at most 60 KB each.
    for (const font of fonts) {
      expect((await (await request.get('/' + font)).body()).length).toBeLessThanOrEqual(60 * 1024);
    }
    for (const asset of [...assets, ...lazy, ...fonts]) {
      const response = await request.get('/' + asset);
      expect(response.status(), asset).toBe(200);
      expect(response.headers()['cache-control'], asset).toBe('public, max-age=31536000, immutable');
    }
  });

  // FRONTEND-AND-UX §3: the five defaults of the school theme sit in @layer sk-defaults, so the
  // unlayered school theme (GET /theme.css) wins wherever it is linked.
  test('the school theme wins over the defaults whatever the order', async ({ page }) => {
    await page.goto('/');
    // The page links the school theme, and the browser has applied it under the strict policy.
    const themes = () =>
      page.evaluate(() =>
        [...document.styleSheets]
          .filter((sheet) => sheet.href?.endsWith('/theme.css'))
          .map((sheet) => [...sheet.cssRules].map((rule) => rule.cssText).join('')),
      );
    await expect.poll(themes).toHaveLength(1);
    expect((await themes())[0]).toContain('--sk-h: 220');
    await expect(page.getByTestId('auth.login.school')).toBeVisible();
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

    // Another theme in the place of the served one: an unlayered rule as the very first rule of the
    // app's own stylesheet, earlier than every default. Without the layer the defaults that follow
    // would win.
    await page.evaluate(() => {
      const sheets = [...document.styleSheets];
      sheets.find((sheet) => sheet.href?.endsWith('/theme.css'))!.disabled = true;
      sheets.find((sheet) => sheet.href?.includes('/base-'))!.insertRule(':root{--sk-h:10}', 0);
    });
    expect(await primary()).toBe('oklch(0.5 0.11 10)');

    // And as a later stylesheet.
    await page.evaluate(() => {
      [...document.styleSheets].find((sheet) => sheet.href?.includes('/base-'))!.deleteRule(0);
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

    // Without a word from the test the clock stands at the fixtures' instant, never at the real
    // time: Monday, 11 January 2027, 08:00 in Zurich (the one place that spells it out; tests use
    // server.start).
    expect(server.start.toISOString()).toBe('2027-01-11T07:00:00.000Z');
    expect((await server.clock.now()).getTime()).toBe(server.start.getTime());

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

  // The control listener is not part of what it measures: however many calls a test makes at once,
  // GET /stats counts the same goroutines, and the leak check that ends the test finds the server at rest.
  for (const calls of [2, 4]) {
    test(`${calls} control calls at once do not count as a leak`, async ({ server }) => {
      const before = await server.stats();
      const answers = await Promise.all(
        Array.from({ length: calls }, (_, i) => (i % 2 === 0 ? server.stats() : server.clock.now())),
      );
      expect(answers).toHaveLength(calls);
      await expect.poll(async () => (await server.stats()).goroutines).toBe(before.goroutines);
    });
  }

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

  // The mechanism of AGENTS.md §6.8 "Mail": the seeded personas have the same addresses in every
  // database clone, and all servers write to one Mailpit. The test build's mail transport tags
  // every recipient with its database; the fixture computes the same address and matches it exactly.
  test('mail to a seeded address reaches only the test of the server that sent it', async ({
    mail,
    server,
    launch,
  }) => {
    const nora = 'nora.keller@demo.schulkern.test';
    const eleonora = 'eleonora.keller@demo.schulkern.test';
    const second = await launch();
    const other = mailFor(second.database);

    expect(mail.address(nora)).toBe(`nora.keller+${server.database}@demo.schulkern.test`);
    expect(other.address(nora)).toBe(`nora.keller+${second.database}@demo.schulkern.test`);
    expect(await mail.to(nora)).toEqual([]);

    // Both servers write to the same seeded address; this one also to an address that ends alike.
    await server.sendMail({ to: [nora], subject: 'Ihr Anmeldelink', text: 'Grüezi\nIhr Anmeldelink' });
    await second.sendMail({ to: [nora], subject: 'Der Link der anderen', text: 'Grüezi' });
    await server.sendMail({ to: [eleonora], subject: 'Für Eleonora', text: 'Grüezi' });

    await expect.poll(async () => (await mail.to(nora)).map((m) => m.subject)).toEqual(['Ihr Anmeldelink']);
    await expect.poll(async () => (await mail.to(eleonora)).map((m) => m.subject)).toEqual(['Für Eleonora']);
    await expect.poll(async () => (await other.to(nora)).map((m) => m.subject)).toEqual(['Der Link der anderen']);
    // Still only its own mail, now that all three messages are in the shared inbox.
    const messages = await mail.to(nora);
    expect(messages.map((m) => m.subject)).toEqual(['Ihr Anmeldelink']);
    expect(messages[0]).toMatchObject({ from: 'schule@demo.schulkern.test', to: [mail.address(nora)] });
    expect(messages[0]!.text).toContain('Grüezi');

    // An address is a seed address: a tag of one's own or a list is refused, by the fixture and by the transport.
    expect(() => mail.address(mail.address(nora))).toThrow('not a seed address');
    expect(() => mail.address('nora.keller')).toThrow('not a seed address');
    await expect(server.sendMail({ to: [mail.address(nora)], subject: 'x', text: 'y' })).rejects.toThrow(
      'without a tag',
    );
  });
});
