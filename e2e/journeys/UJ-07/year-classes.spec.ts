import { expect, test } from '../../fixtures';
import { group, inPreparation, schoolClass } from '../../fixtures/school-year';

// UJ-07: the classes of the new year, and where a group goes (slice 11A.2b, REQ-CUST-ACAD-080, REQ-CUST-ACAD-081; board Rollover).

test.describe('UJ-07 the classes of the next school year', () => {
  test('a new class takes two groups, the empty one goes, the current year stays @UJ-07.S22', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-24');
    await page.goto('/school-year');
    // A class with children cannot be removed.
    await schoolClass(page, 'OS 8/9').getByTestId('schoolyear.class.edit').click();
    await expect(page.getByTestId('schoolyear.class.remove')).toBeDisabled();
    await page.getByTestId('schoolyear.class.cancel').click();

    await page.getByTestId('schoolyear.class.add').click();
    await page.getByTestId('schoolyear.class.name').fill('OS 9');
    await page.getByTestId('schoolyear.class.teacher').selectOption('Simon Hunziker');
    await page.getByTestId('schoolyear.class.places').fill('12');
    await shot('UJ-07.S22', 'Rollover');
    await page.getByTestId('schoolyear.class.save').click();
    await expect(schoolClass(page, 'OS 9')).toContainText('0 Kinder, 12 Plätze');

    await group(page, 'OS 7/8', 'OS 9').getByTestId('schoolyear.group.to').selectOption('OS 9');
    await expect(schoolClass(page, 'OS 9')).toContainText('5 Kinder');
    await group(page, 'OS 8/9', 'OS 9').getByTestId('schoolyear.group.to').selectOption('OS 9');
    await expect(schoolClass(page, 'OS 9')).toContainText('9 Kinder, 12 Plätze');
    await expect(schoolClass(page, 'OS 8/9')).toContainText('0 Kinder');

    await schoolClass(page, 'OS 8/9').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.remove').click();
    await expect(schoolClass(page, 'OS 8/9')).toHaveCount(0);
    await schoolClass(page, 'OS 7/8').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.places').fill('12');
    await page.getByTestId('schoolyear.class.save').click();
    await expect(schoolClass(page, 'OS 7/8')).toContainText('13 Kinder, 12 Plätze');
    await expect(schoolClass(page, 'OS 7/8').getByTestId('schoolyear.class.full')).toHaveText('zu gross');
    await shot('UJ-07.S22', 'Rollover');

    // The class of 2026/27 is as before.
    await page.goto('/people/classes');
    await expect(page.getByTestId('people.classes.table')).toContainText('OS 8/9');
    await expect(page.getByTestId('people.classes.table')).toContainText('Simon Hunziker');
  });
});
