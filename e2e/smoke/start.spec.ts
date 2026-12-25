import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures';
import { signIn, signInByLink, useSession } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// REQ-TECH-SYS-004: everything a start page needs comes in one wave. boot.js names the files of the start page this device opened last
// (frontend/scripts/starts.mjs), and a file that is missing there is found one step later, after a way to the server and back. The size and
// the number of the files are judged in the build (ci/start-files.mjs); here a real browser says that a page asks for nothing else.

/**
 * Opens the app anew and answers with the JavaScript and the sheets that nobody had asked for before the app itself ran. What index.html and
 * boot.js ask for is noted (beforeEach) when the document has been read: the browser runs the app's module only after that, so a file the app adds to the
 * page later, once it knows the session (core/start-files.ts), counts as found late.
 */
async function foundLate(page: Page): Promise<string[]> {
  await page.goto('/');
  await expect(page.locator('main h1').first()).toBeVisible();
  return page.evaluate(() => {
    const early = new Set((window as unknown as { early: string[] }).early);
    return performance
      .getEntriesByType('resource')
      .map((entry) => entry.name)
      .filter((name) => /\.(js|css)$/.test(new URL(name).pathname) && !early.has(name))
      .map((name) => new URL(name).pathname);
  });
}

test.describe('the start pages load in one wave', () => {
  test.use({ features: 'epochs,meals' });

  // Once for each test: every page load of it runs the script.
  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => {
      // Nothing of the pages behind this one is loaded ahead (core/shell/offline-ready.ts).
      Object.defineProperty(navigator, 'connection', { value: { saveData: true } });
      document.addEventListener('readystatechange', () => {
        if (document.readyState !== 'interactive') return;
        (window as unknown as { early: string[] }).early = [
          ...[...document.querySelectorAll<HTMLLinkElement>('link[href]')].map((link) => link.href),
          ...[...document.scripts].map((script) => script.src),
        ];
      });
    });
  });

  for (const [who, start, url] of [
    ['karin', 'overview', '/overview'],
    ['lukas', 'teacher', '/'],
    ['thomas', 'home', '/'],
    ['elena', 'kitchen', '/kitchen'],
  ] as const) {
    test(`${start}: the device knows it from the visit before`, async ({ page }) => {
      await useSession(page, who);
      await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe(start);
      expect(await foundLate(page)).toEqual([]);
      await expect(page).toHaveURL(url);
    });
  }

  test('pickup: the care staff, who sign in with their second factor', async ({ page, server, mail }) => {
    await signIn(page, server, mail, seed.people.claudia.email);
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe('pickup');
    expect(await foundLate(page)).toEqual([]);
    await expect(page).toHaveURL('/pickup');
  });

  test('week: a guardian, and nothing is left of it once she has signed out: the sign-in page loads in one wave too', async ({
    page,
    server,
    mail,
  }) => {
    await page.goto(await signInByLink(page, server, mail, seed.people.mirjam.email));
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe('week');
    expect(await foundLate(page)).toEqual([]);

    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.signout').click();
    await expect(page).toHaveURL('/login');
    // The next visitor of this device loads the sign-in page alone.
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBeNull();
    expect(await foundLate(page), 'the files of the sign-in page').toEqual([]);
    await expect(page).toHaveURL('/login');
    await expect(page.getByTestId('auth.login.send')).toBeVisible();
    const ahead = await page.evaluate(() => document.querySelectorAll('link[rel="modulepreload"]').length);
    expect(ahead, 'and not those of the signed-in area').toBeLessThan(15);
  });
});
