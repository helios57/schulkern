import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { become } from '../../fixtures/demo';
import { seed } from '../../fixtures/seed';

// UJ-02.S110, E105 (#432, feature epochs, boards TeacherWeek and Catalog; REQ-TECH-RPC-008): the arrow back leads to the page she came
// from, by its name and as she left it, as the browser's back button does.

const { karin, lukas } = seed.people;
const place = (page: Page) => page.getByTestId('shell.main').evaluate((main) => Math.round(main.scrollTop));
/** The offerings of the start page of a teacher: in the grid of the week, or in the list of a phone. */
const offeringOf = (page: Page) =>
  page.getByTestId('week.row').or(page.getByTestId('week.cell.slot')).filter({ visible: true });

test.describe('UJ-02 the arrow back', () => {
  test.use({ demo: true });

  test('Lukas comes back to the module of his start page, the office to the filtered list of an epoch @UJ-02.S110 @phone', async ({
    page,
    newPage,
    shot,
  }) => {
    await page.goto('/demo');
    await become(page, lukas.persona);
    const row = offeringOf(page).last();
    await row.hover();
    const left = await place(page);
    expect(left).toBeGreaterThan(100);
    await row.click();
    const back = page.getByTestId('tm.back');
    await expect(back).toHaveText('Start');
    await expect.poll(() => place(page)).toBe(0);
    await back.click();
    await expect(page).toHaveURL('/');
    await expect.poll(() => place(page)).toBe(left);
    await expect(row).toBeInViewport();
    await shot('UJ-02.S110', 'TeacherWeek');

    // Epoch 4, a text and a weekday, further down; the page of an offering names the list of its epoch.
    const office = await newPage();
    await office.goto('/demo');
    await become(office, karin.persona, '/overview');
    await office.goto('/modules/catalog');
    await office.getByTestId('catalog.epoch').nth(3).click();
    await expect(office.getByTestId('catalog.card.title')).toContainText('Epoche 4');
    await office.getByTestId('catalog.search').fill('e');
    await office.getByTestId('catalog.day.2').click();
    const title = office.getByTestId('catalog.row.title').last();
    await title.hover();
    const from = await place(office);
    expect(from).toBeGreaterThan(100);
    const count = await office.getByTestId('catalog.count').innerText();
    const asLeft = async () => {
      await expect(office).toHaveURL(/\/modules\/catalog\?epoch=/);
      await expect(office.getByTestId('catalog.search')).toHaveValue('e');
      await expect(office.getByTestId('catalog.day.2')).toHaveAttribute('aria-pressed', 'true');
      await expect(office.getByTestId('catalog.count')).toHaveText(count);
      await expect.poll(() => place(office)).toBe(from);
    };
    await title.click();
    await expect(office.getByTestId('offeringDetail.back')).toHaveText('Angebote');
    await office.getByTestId('offeringDetail.back').click();
    await asLeft();
    // The back button of the browser does the same.
    await title.click();
    await expect(office.getByTestId('offeringDetail.back')).toBeVisible();
    await office.goBack();
    await asLeft();
    await shot('UJ-02.S110', 'Catalog', office);
    // *Module* of the menu is no way back: the list starts again.
    await office.getByTestId('shell.nav.overview').click();
    await office.getByTestId('shell.nav.modules').click();
    await expect(office.getByTestId('catalog.search')).toHaveValue('');
    await expect.poll(() => place(office)).toBe(0);
  });

  test('the arrow names the view she came from, never leads round in a circle, and is the page above when she came from none @UJ-02.E105', async ({
    page,
    shot,
  }) => {
    await page.goto('/demo');
    await become(page, lukas.persona);
    const back = page.getByTestId('tm.back');
    await page.goto('/modules/catalog?view=timetable');
    await page.getByTestId('timetable.slot').first().click();
    await page.getByTestId('timetable.detail.open').click();
    await expect(back).toHaveText('Nach Zeitfenstern');
    const offering = page.url();
    await back.click();
    await expect(page).toHaveURL(/\/modules\/catalog\?view=timetable/);
    await expect(page.getByTestId('timetable.week')).toBeVisible();

    // A page she opens again on the way has the way back it had: from the offering to its form and back, the arrow is no circle.
    await page.goto('/');
    const mine = offeringOf(page).first();
    await mine.click();
    await page.getByTestId('tm.edit').click();
    await page.getByTestId('offeringEdit.back').click();
    await expect(back).toHaveText('Start');

    // The link of a colleague, or a reload: she came from no page of Schulkern.
    await page.goto(offering);
    await expect(back).toHaveText('Start');
    await back.click();
    await expect(page).toHaveURL('/');
    await expect(offeringOf(page).first()).toBeAttached();
    expect(await place(page)).toBe(0);
    await shot('UJ-02.E105', 'TeacherWeek');
  });
});
