import { expect, test } from '../../fixtures';
import { asStaff, nextYear, releaseDates } from '../../fixtures/early-dates';
import { child, createYear, inPreparation } from '../../fixtures/school-year';

// UJ-07: the school admin removes a school year in which nothing is planned (slice 11A.2b, REQ-CUST-ACAD-080; board Rollover).

test.describe('UJ-07 the prepared year is removed', () => {
  test('an empty year is removed and whoever saw its dates is told; one with a child who enters stays @UJ-07.E27 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-06-15');
    const lukas = await newPage();
    await asStaff(lukas, server, mail, 'lukas');

    // Nothing is planned in it yet: it goes, and is there again when it is created anew. The team has its dates already and hears that they are gone.
    await page.goto('/school-year/remove');
    await expect(page.getByTestId('schoolyear.remove.text')).toBeVisible();
    await expect(page.getByTestId('schoolyear.remove.team')).toHaveCount(0);
    await releaseDates(page, server, await nextYear(page, server));
    await expect(page.getByTestId('schoolyear.remove.team')).toContainText(
      'Das Team sieht Teile des Schuljahrs 2027/28 schon',
    );
    await expect(page.getByTestId('schoolyear.remove.text')).toContainText('noch nichts geplant');
    await page.getByTestId('schoolyear.remove').click();
    await expect(page).toHaveURL('/settings');
    await page.goto('/school-year');
    await expect(page.getByTestId('schoolyear.none')).toBeVisible();
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('notifications.entry').first()).toContainText('2027/28');
    await expect(lukas.getByTestId('notifications.entry').first()).toContainText('Du siehst sie im Moment nicht mehr');
    await createYear(page, server, true);
    await page.goto('/school-year/remove');
    await expect(page.getByTestId('schoolyear.remove.text')).toContainText('Ferien und freie Tage eingetragen (1)');

    // A child who enters keeps the year.
    await page.goto('/school-year/children');
    await page.getByTestId('schoolyear.children.add').click();
    await page.getByTestId('schoolyear.new.first').fill('Noa');
    await page.getByTestId('schoolyear.new.last').fill('Zimmerli');
    await page.getByTestId('schoolyear.new.grade').selectOption('1');
    await page.getByTestId('schoolyear.new.save').click();
    await expect(child(page, 'Noa Zimmerli')).toBeVisible();
    await page.getByTestId('schoolyear.tab.overview').click();
    await page.getByTestId('schoolyear.remove.open').click();
    await expect(page.getByTestId('schoolyear.remove.not')).toContainText('weil darin schon etwas geplant ist');
    await expect(page.getByTestId('schoolyear.remove')).toHaveCount(0);
    await shot('UJ-07.E27', 'Rollover');
  });
});
