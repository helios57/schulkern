import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { pdfText } from '../../fixtures/exports';
import { download, setUpPlaces } from '../../fixtures/lists';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S170, S171: the one search of every list with people (REQ-CUST-GOV-078, issue 505; boards CoachList, StaffPlan, People, CoachListPdf, AuditTrail). That
// every list has it: ci (frontend/scripts/check-lists.mjs) and UJ-17.E150.

const field = (page: Page) => page.getByTestId('search');
const found = (page: Page) => page.getByTestId('search.found');
const coachees = (page: Page) => page.getByTestId('lists.coachee');

test.describe('UJ-17 the search of the lists', () => {
  test('a name in any order, the class and the role find somebody; the numbers follow, and the next time the field is empty @UJ-17.S170 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await useSession(page, 'andrea');
    const all = seed.roster.students.length;
    await page.goto('/lists/coaches');
    await expect(coachees(page)).toHaveCount(all);
    const kellers = seed.roster.students.filter((s) => s.lastName === 'Keller');
    await field(page).fill('keller');
    await expect(coachees(page)).toHaveCount(kellers.length);
    await expect(found(page)).toHaveText(`${kellers.length} von ${all}`);
    // The browser's print leaves the field out and says in its head that this is a part of the list.
    await page.emulateMedia({ media: 'print' });
    await expect(field(page)).toBeHidden();
    await expect(page.getByTestId('shell.print.head')).toContainText(`Suche: «keller», ${kellers.length} von ${all}`);
    await page.emulateMedia({ media: null });
    await field(page).fill('keller leo 3./4.');
    await expect(coachees(page)).toHaveCount(1);
    await expect(page.getByTestId('lists.coach.count')).toHaveText('1 Kind');
    await shot('UJ-17.S170', 'CoachList');
    // It works together with the filter by site, and says so when nobody is left.
    await page.getByTestId('lists.filter.site').selectOption({ label: seed.grids.sites[0]!.name });
    await expect(page.getByTestId('search.none')).toContainText('Niemand gefunden.');
    await page.getByTestId('search.clear').click();
    await expect(field(page)).toBeFocused();
    await expect(field(page)).toHaveValue('');
    await expect(coachees(page).first()).toBeVisible();

    // The filter is kept, the word is not, and it stands in no address.
    await field(page).fill('wenger');
    await expect(coachees(page)).toHaveCount(1);
    expect(page.url()).not.toContain('wenger');
    await expect(page.locator('[data-kept$=" "]')).toHaveCount(1);
    await page.getByTestId('people.tab.classList').click();
    await expect(page.getByTestId('lists.classes.total')).toBeVisible();
    await page.getByTestId('people.tab.coaches').click();
    await expect(field(page)).toHaveValue('');
    await expect(page.getByTestId('lists.filter.site').locator('option:checked')).toHaveText(seed.grids.sites[0]!.name);
    expect(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain('wenger');

    // Adults are found by their role too.
    await page.goto('/people/staff-plan');
    const without = page.getByTestId('staff.without.row');
    await expect(without.filter({ hasText: 'Lukas Meier' })).toBeVisible();
    await field(page).fill('sekretariat');
    await expect(without).toHaveCount(1);
    await expect(without).toContainText('Andrea Brunner');
    await shot('UJ-17.S170', 'StaffPlan');
    await page.goto('/people');
    await page.getByTestId('people.list.group.staff').click();
    await page.getByTestId('people.list.search').fill('meier lehrperson');
    await expect(page.getByTestId('people.list.name')).toHaveText([/^Lukas Meier/]);
    await shot('UJ-17.S170', 'People');
  });

  test('the PDF holds whom the page shows and names the word; the trail only says how many @UJ-17.S171', async ({
    page,
    newPage,
    shot,
  }) => {
    await useSession(page, 'andrea');
    await page.goto('/lists/coaches');
    await field(page).fill('keller');
    await expect(coachees(page).first()).toBeVisible();
    const n = await coachees(page).count();
    const text = pdfText((await download(page, 'lists.coaches.pdf')).data);
    expect(text).toContain('Suche: «keller»');
    expect(text).toContain('Leo K.');
    expect(text).not.toContain('Mael W.');
    await shot('UJ-17.S171', 'CoachList');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/audit');
    const row = karin.getByTestId('audit.row').filter({ hasText: 'Coach-Liste als PDF' });
    await expect(row).toContainText(`${n} von ${seed.roster.students.length} Kindern`);
    await expect(row).not.toContainText(/keller/i);
    await shot('UJ-17.S171', 'AuditTrail', karin);
  });
});
