import { expect, test } from '../../fixtures';
import { child, inPreparation, openChild, schoolClass } from '../../fixtures/school-year';

// UJ-07: many children in one step, and exactly back (slice 11A.2b, REQ-CUST-ACAD-081; boards Rollover, YearStudents).

const five = ['Ben Aeschlimann', 'Ella Mathys', 'Jan Fischer', 'Lia Bachmann', 'Nils Jost'];

test.describe('UJ-07 many children in one step', () => {
  test('five children without a coach get one, back, and another one @UJ-07.S21 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-24');
    await page.goto('/school-year/children');
    await openChild(page, 'Ida Kälin');
    await page.getByTestId('schoolyear.child.goes').check();
    await page.getByTestId('schoolyear.child.save').click();
    await openChild(page, 'Mara Egli');
    await page.getByTestId('schoolyear.child.coach').selectOption('Petra Lang');
    await page.getByTestId('schoolyear.child.save').click();
    await expect(page.getByTestId('schoolyear.done')).toContainText('Mara Egli ist geändert.');

    // The new Basisstufe has no class teacher any more: whoever had her as a coach has none.
    await page.getByTestId('schoolyear.tab.overview').click();
    await schoolClass(page, 'Basisstufe').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.teacher').selectOption('keine');
    await shot('UJ-07.S21', 'Rollover');
    await page.getByTestId('schoolyear.class.save').click();
    await expect(schoolClass(page, 'Basisstufe')).toContainText('ohne Klassenlehrperson');

    await page.getByTestId('schoolyear.tab.children').click();
    await page.getByTestId('schoolyear.filter.show').selectOption('Ohne Coach');
    await expect(page.getByTestId('schoolyear.child.name')).toHaveCount(5);
    await page.getByTestId('schoolyear.filter.search').fill(five[0]!);
    await expect(page.getByTestId('schoolyear.child.name')).toHaveText([five[0]!]);
    await expect(page.getByTestId('search.found')).toHaveText('1 von 5');
    await page.getByTestId('schoolyear.filter.search').fill('');
    await page.getByTestId('schoolyear.children.all').check();
    await page.getByTestId('schoolyear.children.edit').click();
    for (const name of five) await expect(page.getByTestId('schoolyear.step.names')).toContainText(name);
    await expect(page.getByTestId('schoolyear.step')).toContainText('Niemand wird benachrichtigt.');
    await page.getByTestId('schoolyear.step.coach').selectOption('Ruth Ammann');
    await shot('UJ-07.S21', 'YearStudents');
    await page.getByTestId('schoolyear.step.save').click();
    await expect(page.getByTestId('schoolyear.done')).toHaveText('5 Kinder geändert. Niemand wird benachrichtigt.');
    await expect(page.getByTestId('schoolyear.children.empty')).toBeVisible();
    await shot('UJ-07.S21', 'YearStudents');

    await page.getByTestId('schoolyear.undo').click();
    await expect(page.getByTestId('schoolyear.done')).toContainText('Es ist wieder wie vorher.');
    await expect(page.getByTestId('schoolyear.child.name')).toHaveCount(5);

    await page.getByTestId('schoolyear.children.all').check();
    await page.getByTestId('schoolyear.children.edit').click();
    await page.getByTestId('schoolyear.step.coach').selectOption('Petra Lang');
    await page.getByTestId('schoolyear.step.save').click();
    await expect(page.getByTestId('schoolyear.children.empty')).toBeVisible();
    await page.getByTestId('schoolyear.filter.show').selectOption('Alle');
    for (const name of five)
      await expect(child(page, name).getByTestId('schoolyear.child.meta')).toContainText('Petra Lang');
    // One entry in the audit trail per child each time: three times 5, beside those of Ida and Mara.
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.audit').click();
    await expect(
      page.getByTestId('audit.action.chip').filter({ hasText: 'Schuljahr in Vorbereitung: Kind' }),
    ).toHaveCount(17);
  });
});
