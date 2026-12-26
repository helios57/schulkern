import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures';
import { DIABETES, writeImportant } from '../fixtures/emergency-list';
import { HALF, fillChange, openSchedule } from '../fixtures/half-days';
import { openHealth, studentId, withRpc } from '../fixtures/health';
import { signIn, signInByLink, useSession } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// REQ-TECH-SYS-004: everything a start page needs comes in one wave. boot.js names the files of the start page this device opened last
// (frontend/scripts/starts.mjs), and a file that is missing there is found one step later, after a way to the server and back. The size and
// the number of the files are judged in the build (ci/start-files.mjs); here a real browser says that a page asks for nothing else.

/**
 * Opens the app anew and answers with the JavaScript and the sheets that nobody had asked for before the app itself ran. What index.html and
 * boot.js ask for is noted (beforeEach) when the document has been read: the browser runs the app's module only after that, so a file the app adds to the
 * page later, once it knows the session (core/start-files.ts), counts as found late. `shown` waits for what comes after the heading.
 */
async function foundLate(
  page: Page,
  shown: () => Promise<void> = async () => undefined,
  address = '/',
): Promise<string[]> {
  await page.goto(address);
  await expect(page.locator('main h1').first()).toBeVisible();
  await shown();
  return page.evaluate(() => {
    const early = new Set((window as unknown as { early: string[] }).early);
    return performance
      .getEntriesByType('resource')
      .map((entry) => entry.name)
      .filter((name) => /\.(js|css)$/.test(new URL(name).pathname) && !early.has(name))
      .map((name) => new URL(name).pathname);
  });
}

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

test.describe('the start pages load in one wave', () => {
  test.use({ features: 'epochs,meals' });

  for (const [who, start, url] of [
    ['karin', 'overview yearTodo', '/overview'],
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

  test('planner: a student who opens it by its address', async ({ page, server, mail }) => {
    await page.goto(
      await signInByLink(page, server, mail, seed.roster.students.find((s) => s.name === 'Olivia Nyffeler')!.email),
    );
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe('week');
    expect(await foundLate(page, () => expect(page.getByTestId('plan.grid')).toBeVisible(), '/plan')).toEqual([]);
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
    const [ahead, own] = await page.evaluate(() => {
      const list = (window as unknown as { skFilesOf: (start: string, locale: string) => string[] }).skFilesOf;
      return [
        [...document.querySelectorAll('link[rel="modulepreload"]')].map((link) => link.getAttribute('href')!).sort(),
        list('login', document.documentElement.lang)
          .filter((file) => file.endsWith('.js'))
          .sort(),
      ];
    });
    expect(ahead, 'its own list').toEqual(own);
    // The list follows what the build finds behind the page: an import from the signed-in area would lengthen both.
    const texts = await Promise.all(ahead.map(async (file) => (await page.request.get(file)).text()));
    expect(
      ahead.filter((_, i) => texts[i]!.includes('shell.account.signout')),
      'no file of the signed-in area',
    ).toEqual([]);
    expect(ahead.length, 'nor more files than the page needs').toBeLessThanOrEqual(15);
  });
});

test.describe('the rows that features add to a start page load with it', () => {
  test.use({ features: 'health,schedules' });

  test('overview: the half-days, the revoked consents and the emergency list', async ({
    page,
    newPage,
    server,
    mail,
  }) => {
    // Something for each row to say: Mirjam asks for other half-days for Leo and reports a change of his important information.
    await useSession(page, 'karin');
    await expect
      .poll(() => page.evaluate(() => localStorage.getItem('sk.start')))
      .toBe('overview yearTodo halfDays safetyFlags emergencyTasks');
    const leo = await withRpc(page, server, (rpc) => studentId(rpc, 'Leo Keller'));
    await withRpc(page, server, (rpc) => writeImportant(rpc, leo, DIABETES));
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await openSchedule(mirjam, 'Leo');
    await fillChange(mirjam, { flip: [HALF.thuAfternoon], from: '2027-02-08', reason: 'Fussballtraining' });
    await mirjam.getByTestId('schedule.form.send').click();
    await expect(mirjam.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');
    await openHealth(mirjam, 'Leo');
    await mirjam.getByTestId('important.edit').click();
    await mirjam.getByTestId('important.text').fill('Diabetes – Pumpe am Gurt');
    await mirjam.getByTestId('important.send').click();
    await expect(mirjam.getByTestId('important.waiting.text')).toHaveText('Diabetes – Pumpe am Gurt');

    const late = await foundLate(page, async () => {
      await expect(page.getByTestId('people.dashboard.halfDays')).toBeVisible();
      await expect(page.getByTestId('people.dashboard.importantInfo')).toBeVisible();
      // Nobody has revoked a consent: the row is there and says nothing.
      await expect(page.locator('sk-open-safety-flags')).toBeAttached();
    });
    expect(late).toEqual([]);
  });
});

test.describe('the row of the year reports loads with the page', () => {
  test.use({ features: 'epochs,learning' });

  test('teacher: the open fields', async ({ page }) => {
    await useSession(page, 'lukas');
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe('teacher openFields');
    // No field waits for him: the row is there and says nothing.
    expect(await foundLate(page, () => expect(page.locator('sk-yr-open-line')).toBeAttached())).toEqual([]);
  });
});

test.describe('the hint of the phone list loads with the page', () => {
  test.use({ features: 'epochs,comm' });

  test('week: a guardian whose numbers the office has not touched', async ({ page, server, mail }) => {
    await page.goto(await signInByLink(page, server, mail, seed.people.mirjam.email));
    await expect.poll(() => page.evaluate(() => localStorage.getItem('sk.start'))).toBe('week phoneHint');
    expect(await foundLate(page, () => expect(page.locator('sk-phone-hint')).toBeAttached())).toEqual([]);
  });
});
