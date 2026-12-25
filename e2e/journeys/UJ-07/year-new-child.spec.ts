import { expect, test } from '../../fixtures';
import { signIn, storedFactor } from '../../fixtures/login';
import { child, inPreparation, schoolClass } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07: a child enters with the new year (slice 11A.2b, REQ-CUST-ACAD-080; board YearStudents). She is only in 2027/28, and nobody is told.

test.describe('UJ-07 a new child in the next school year', () => {
  test('the secretary adds Noa with her mother, and 2026/27 does not know her @UJ-07.S28 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-06-02');
    const andrea = await newPage();
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await signIn(andrea, server, mail, seed.people.andrea.email);
    await server.quiesce();
    const told = (await mail.recipients()).length;
    await andrea.goto('/people');
    const people = andrea.getByTestId('people.list.counts');
    await expect(people).toContainText('55');
    const before = (await people.textContent())!;

    await andrea.goto('/school-year/children');
    await andrea.getByTestId('schoolyear.children.add').click();
    await andrea.getByTestId('schoolyear.new.save').click();
    await expect(andrea.getByTestId('schoolyear.new.first')).toHaveAccessibleDescription(/Vorname/);
    await andrea.getByTestId('schoolyear.new.first').fill('Noa');
    await andrea.getByTestId('schoolyear.new.last').fill('Zimmerli');
    await andrea.getByTestId('schoolyear.new.birth').fill('14.02.2022');
    await andrea.getByTestId('schoolyear.new.grade').selectOption('1');
    await andrea.getByTestId('schoolyear.new.class').selectOption('Basisstufe');
    await andrea.getByTestId('schoolyear.new.gFirst').fill('Vera');
    await andrea.getByTestId('schoolyear.new.gLast').fill('Zimmerli');
    await andrea.getByTestId('schoolyear.new.gEmail').fill('vera.zimmerli@example.ch');
    await expect(andrea.getByTestId('schoolyear.new.later')).toHaveText(
      'Niemand wird benachrichtigt. Einladen kannst du Vera Zimmerli erst später.',
    );
    await shot('UJ-07.S28', 'YearStudents', andrea);
    await andrea.getByTestId('schoolyear.new.save').click();

    await expect(andrea.getByTestId('schoolyear.done')).toHaveText(
      'Noa Zimmerli ist im neuen Schuljahr dabei. Niemand wird benachrichtigt.',
    );
    const noa = child(andrea, 'Noa Zimmerli');
    await expect(noa.getByTestId('schoolyear.child.mark')).toHaveText('Neu');
    await expect(noa.getByTestId('schoolyear.child.meta')).toContainText('Basisstufe · Miriam Hofer');
    await andrea.getByTestId('schoolyear.tab.overview').click();
    await expect(schoolClass(andrea, 'Basisstufe')).toContainText('8 Kinder');

    // The numbers of 2026/27 do not have her, and her mother is neither told nor waiting for an invitation.
    await andrea.goto('/people');
    await expect(people).toHaveText(before);
    await andrea.goto('/people/invitations');
    await expect(andrea.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(andrea.getByText('Zimmerli')).toHaveCount(0);
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
  });
});
