import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';

// UJ-02.S109 (#431, feature epochs, board Enrolments; REQ-TECH-RPC-008): the menu marks one entry only.

/** The marked entries of the menu. */
const marked = (page: Page) => page.locator('nav.sk-menu a[aria-current="page"]');

test.describe('UJ-02 the marked entry of the menu', () => {
  test('one entry of the menu is marked on every page of a teacher, the office, a student and her mother @UJ-02.S109 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.quiesce();
    await useSession(page, 'lukas');
    await page.goto('/');
    for (const [id, start] of [
      ['modules', /\/modules(\?|$)/],
      ['enrolments', /\/modules\/enrolments/],
      ['coachees', /\/coachees/],
      ['daysheet', /\/modules\/daysheet/],
      ['lists', /\/lists\//],
      ['modules', /\/modules(\?|$)/],
      ['start', /\/$/],
    ] as const) {
      await openEntry(page, id);
      await expect(page).toHaveURL(start);
      await expect(marked(page)).toHaveCount(1);
      await expect(marked(page)).toHaveAttribute('data-e2e', `shell.nav.${id}`);
      if (id === 'enrolments') await shot('UJ-02.S109', 'Enrolments');
    }
    // A page below *Module* that is no entry itself belongs to *Module*.
    await page.goto('/modules/catalog');
    await expect(marked(page)).toHaveAttribute('data-e2e', 'shell.nav.modules');

    const office = await newPage();
    await useSession(office, 'karin');
    await office.goto('/modules/enrolments');
    await expect(marked(office)).toHaveAttribute('data-e2e', 'shell.nav.modules');
    await office.goto('/modules/daysheet');
    await expect(marked(office)).toHaveAttribute('data-e2e', 'shell.nav.daysheet');
  });
});
