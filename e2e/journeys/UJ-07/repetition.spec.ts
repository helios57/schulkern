import { expect, test } from '../../fixtures';
import { signInByLink } from '../../fixtures/login';
import { child, inPreparation, openChild, schoolClass } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07: a child repeats the year, and her family hears nothing before the release (slice 11A.2b, REQ-CUST-ADM-008; boards PersonDetail,
// YearStudents).

const mother = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;

test.describe('UJ-07 a child repeats the year', () => {
  test('Mael repeats the 4. Klasse from 2027/28, quietly, and back @UJ-07.S6', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-20');
    const home = await newPage();
    await signInByLink(home, server, mail, mother.email);
    await home.goto('/account/notifications');
    await server.quiesce();
    const told = (await mail.recipients()).length;

    await page.goto('/people');
    await page.getByTestId('people.list.search').fill('Mael Wyss');
    await page.getByTestId('people.list.row').getByRole('link', { name: 'Mael Wyss' }).click();
    await expect(page.getByTestId('people.yearCard.place')).toHaveText('5. Klasse · 5./6. Klasse · Daniel Ryser');
    await shot('UJ-07.S6', 'PersonDetail');
    await page.getByTestId('people.yearCard.change').click();
    await page.getByTestId('schoolyear.child.grade').selectOption({ label: '6 · 4. Klasse (wiederholt)' });
    await shot('UJ-07.S6', 'YearStudents');
    await page.getByTestId('schoolyear.child.save').click();

    const mael = child(page, 'Mael Wyss');
    await expect(mael.getByTestId('schoolyear.child.meta')).toHaveText('4. Klasse · 3./4. Klasse · Lukas Meier');
    await expect(mael.getByTestId('schoolyear.child.mark').first()).toHaveText('Wiederholt');
    await page.getByTestId('schoolyear.tab.overview').click();
    await expect(schoolClass(page, '5./6. Klasse')).toContainText('8 Kinder');

    // His mother hears nothing.
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
    await expect(home.getByText('2027/28')).toHaveCount(0);

    // One entry in the audit trail, and the proposal again.
    await page.goto('/audit');
    await expect(page.getByTestId('audit.change').filter({ hasText: 'Klassenstufe 4. Klasse' })).toHaveCount(1);
    await page.goto('/school-year/children');
    await openChild(page, 'Mael Wyss');
    await page.getByTestId('schoolyear.child.grade').selectOption({ index: 0 });
    await page.getByTestId('schoolyear.child.save').click();
    await expect(mael.getByTestId('schoolyear.child.meta')).toHaveText('5. Klasse · 5./6. Klasse · Daniel Ryser');
  });
});
