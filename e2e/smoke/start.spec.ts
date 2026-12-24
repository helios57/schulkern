import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures';
import { signInByLink, useSession } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// REQ-TECH-SYS-004: everything a start page needs comes in one wave. boot.js names the files of the start page this device opened last
// (frontend/scripts/starts.mjs), and a file that is missing there is found one step later, after a way to the server and back. The size and
// the number of the files are judged in the build (ci/start-files.mjs); here a real browser says that a page asks for nothing else.

/** The JavaScript and the sheets that arrived before the heading of the page stood there and that nobody had named at the start. */
async function foundLate(page: Page): Promise<string[]> {
  await page.addInitScript(() => {
    // Nothing of the pages behind this one is loaded ahead (core/shell/offline-ready.ts).
    Object.defineProperty(navigator, 'connection', { value: { saveData: true } });
  });
  await page.goto('/');
  await expect(page.locator('main h1').first()).toBeVisible();
  return page.evaluate(() => {
    const named = new Set(
      [
        ...document.querySelectorAll<HTMLLinkElement>('link[rel="modulepreload"], link[rel="preload"]'),
        // What index.html links itself; the sheets of an area are named media/….
        ...document.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]:not([href^="media/"])'),
      ]
        .map((link) => link.href)
        .concat([...document.scripts].map((script) => script.src)),
    );
    return performance
      .getEntriesByType('resource')
      .map((entry) => entry.name)
      .filter((name) => /\.(js|css)$/.test(new URL(name).pathname) && !named.has(name))
      .map((name) => new URL(name).pathname);
  });
}

test.describe('the start pages load in one wave', () => {
  test.use({ features: 'epochs,meals' });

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

  test('week: a guardian on the phone, and nothing is left of it once she has signed out', async ({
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
    await page.goto('/');
    await expect(page).toHaveURL('/login');
    await expect(page.getByTestId('auth.login.send')).toBeVisible();
    const shell = await page.evaluate(() => document.querySelectorAll('link[rel="modulepreload"]').length);
    expect(shell, 'the files of the sign-in page').toBeGreaterThan(0);
    expect(shell, 'and not those of the signed-in area').toBeLessThan(15);
  });
});
