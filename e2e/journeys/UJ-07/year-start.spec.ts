import { expect, test } from '../../fixtures';
import { signIn, storedFactor } from '../../fixtures/login';
import { group } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07: the next school year in preparation (slice 11A.2a, REQ-CUST-ACAD-080, REQ-CUST-ACAD-081, REQ-CUST-GOV-062; board Rollover). In May the
// school admin creates 2027/28 and sees the proposal from the current year. The clock stands at 10.05.2027.

const karin = seed.people.karin;

test.describe('UJ-07 the next school year', () => {
  test('the school admin creates 2027/28 and sees who goes where, nobody is told @UJ-07.S3 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2027-05-10T08:00:00+02:00');
    storedFactor(server, 'karin', karin.email);
    await signIn(page, server, mail, karin.email);
    await expect(page).toHaveURL('/overview');
    await server.quiesce();
    const told = (await mail.recipients()).length;

    // Without a year in preparation the page says where to create it.
    await page.getByTestId('people.dashboard.schoolYear').click();
    await expect(page).toHaveURL('/school-year');
    await expect(page.getByTestId('schoolyear.none')).toContainText('Kein Schuljahr ist in Vorbereitung.');
    await shot('UJ-07.S3', 'Rollover');
    await page.getByTestId('schoolyear.none.create').click();
    await expect(page).toHaveURL('/settings');
    await expect(page.getByTestId('settings.schoolYear')).toHaveCount(0);

    const card = page.getByTestId('settings.calendar');
    await card.getByTestId('settings.calendar.create').click();
    await card.getByTestId('settings.calendar.first').fill('16.08.2027');
    await card.getByTestId('settings.calendar.last').fill('07.07.2028');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('Gespeichert um 08:00');
    const link = page.getByTestId('settings.schoolYear');
    await expect(link).toContainText('Schuljahr 2027/28 vorbereiten');
    await expect(link).toContainText('In Vorbereitung, noch nicht freigegeben');
    await shot('UJ-07.S3', 'SettingsSchool');
    await link.click();

    await expect(page).toHaveURL('/school-year');
    await expect(page.getByTestId('schoolyear.title')).toHaveText('Schuljahr 2027/28');
    await expect(page.getByTestId('schoolyear.days')).toHaveText('16.08.2027 bis 07.07.2028');
    await expect(page.getByTestId('schoolyear.state')).toHaveText('In Vorbereitung');
    await expect(page.getByTestId('schoolyear.quiet')).toHaveText(
      'Eltern und Kinder sehen davon noch nichts, und niemand wird benachrichtigt. Alles gilt erst ab dem 16.08.2027.',
    );
    const number = (id: string) => page.getByTestId(`schoolyear.number.${id}`);
    await expect(number('children')).toContainText('46');
    await expect(number('children')).toContainText('niemand neu');
    await expect(number('goUp')).toContainText('46');
    await expect(number('goUp')).toContainText('8 wechseln die Stufe');
    await expect(number('go')).toContainText('9 schliessen ab');
    await expect(number('open')).toHaveCount(0);

    // The classes of the new year with their class teachers and their children.
    await expect(page.getByTestId('schoolyear.class')).toHaveText([
      /3\.\/4\. Klasse\s*Lukas Meier\s*8 Kinder/,
      /5\.\/6\. Klasse\s*Daniel Ryser\s*9 Kinder/,
      /Basisstufe\s*Miriam Hofer\s*7 Kinder/,
      /OS 7\/8\s*Petra Lang\s*13 Kinder/,
      /OS 8\/9\s*Simon Hunziker\s*9 Kinder/,
    ]);
    // Every group goes to one class; whoever reaches OS 9 goes to OS 8/9.
    const groups = page.getByTestId('schoolyear.group');
    await expect(groups).toHaveCount(10);
    await expect(group(page, 'OS 7/8', 'OS 9').locator('option:checked')).toHaveText('OS 8/9');
    await expect(group(page, 'OS 7/8', 'OS 8').locator('option:checked')).toHaveText('OS 7/8');
    await shot('UJ-07.S3', 'Rollover');

    // The current year is as before, one audit row holds the year, and nobody is told.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.tab.classes').click();
    await expect(page.getByTestId('people.classes.counts')).toHaveText(
      '5 Klassen · 6 Lehrpersonen · 55 Schülerinnen und Schüler',
    );
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(
      page.getByTestId('people.dashboard.audit.what').filter({ hasText: 'Schuljahr und Ferien' }),
    ).toHaveCount(1);
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
  });
});
