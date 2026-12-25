import { expect, test } from '../../fixtures';
import { child, inPreparation, openChild } from '../../fixtures/school-year';

// UJ-07: who goes and who changes in the next school year (slice 11A.2b, REQ-CUST-ACAD-081; board YearStudents). Today nothing changes, and nobody
// is told.

test.describe('UJ-07 the children of the next school year', () => {
  test('Ida goes, Mara gets another coach, and today both are as before @UJ-07.S20 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-20');
    await server.quiesce();
    const told = (await mail.recipients()).length;
    await page.goto('/school-year');
    await page.getByTestId('schoolyear.tab.children').click();
    await expect(page.getByTestId('schoolyear.children.title')).toHaveText('Kinder 2027/28');
    await page.getByTestId('schoolyear.filter.class').selectOption('Basisstufe');
    await expect(page.getByTestId('schoolyear.children.count')).toHaveText('7 Kinder');
    await shot('UJ-07.S20', 'YearStudents');

    await openChild(page, 'Ida Kälin');
    await expect(page.getByTestId('schoolyear.child.today')).toContainText('Heute: 1. Klasse, Basisstufe');
    await page.getByTestId('schoolyear.child.goes').check();
    await expect(page.getByTestId('schoolyear.child.goesHelp')).toContainText('auch nicht am Vertrag und am Konto');
    await shot('UJ-07.S20', 'YearStudents');
    await page.getByTestId('schoolyear.child.save').click();
    await expect(page.getByTestId('schoolyear.done')).toHaveText(
      'Ida Kälin ist geändert. Niemand wird benachrichtigt.',
    );

    await openChild(page, 'Mara Egli');
    await expect(page.getByTestId('schoolyear.child.today')).toContainText(
      'Kindergarten, Basisstufe, Coach Miriam Hofer',
    );
    await expect(page.getByTestId('schoolyear.child.coach').locator('option:checked')).toHaveText(
      'Vorschlag: Miriam Hofer',
    );
    await page.getByTestId('schoolyear.child.coach').selectOption('Petra Lang');
    await page.getByTestId('schoolyear.child.save').click();

    const mara = child(page, 'Mara Egli');
    await expect(mara.getByTestId('schoolyear.child.meta')).toHaveText('1. Klasse · Basisstufe · Petra Lang');
    await expect(mara.getByTestId('schoolyear.child.mark')).toHaveText([
      'Stufe: Kindergarten → Primarschule',
      'Coach von Hand',
    ]);
    const ida = child(page, 'Ida Kälin');
    await expect(ida.getByTestId('schoolyear.child.meta')).toHaveText('Heute: 1. Klasse, Basisstufe');
    await expect(ida.getByTestId('schoolyear.child.mark')).toHaveText('Geht');
    await page.getByTestId('schoolyear.filter.class').selectOption('Basisstufe');
    await expect(page.getByTestId('schoolyear.children.count')).toHaveText('6 Kinder, 1 gehen');
    // The other fields follow the proposal.
    await openChild(page, 'Mara Egli');
    await expect(page.getByTestId('schoolyear.child.class').locator('option:checked')).toHaveText(
      'Vorschlag: Basisstufe',
    );
    await expect(page.getByTestId('schoolyear.child.by')).toContainText('Zuletzt geändert von Karin Tobler');

    // Today both are still in the Basisstufe with Miriam Hofer.
    for (const name of ['Mara Egli', 'Ida Kälin']) {
      await page.goto('/people');
      await page.getByTestId('people.list.search').fill(name);
      await page.getByTestId('people.list.row').getByRole('link', { name }).click();
      await expect(page.getByTestId('people.person.class')).toHaveText('Basisstufe · Klassenlehrperson Miriam Hofer');
      await expect(page.getByTestId('people.person.coach')).toContainText('Miriam Hofer');
    }
    await expect(page.getByTestId('people.yearCard.place')).toHaveText('Nicht mehr an der Schule');
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
  });
});
