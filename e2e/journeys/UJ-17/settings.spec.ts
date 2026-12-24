import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17: the school admin's settings (slice 1B.1, board SettingsSchool): the school's names and
// privacy notice, the school year with its holidays, the sign-in methods and the login grade. The
// school admin uses the session the setup project signed in for real (useSession); the calendar is seed v3 (backend/internal/seed/holidays.go).

const roster = seed.roster;
const calendar = seed.calendar;
const karin = seed.people.karin;

/** dd.MM.yyyy of an ISO day ("2026-08-17" → "17.08.2026"). */
const swissDay = (iso: string) => iso.split('-').reverse().join('.');
/** The dates of a holiday as the list shows them: one date for a day, "12.10.–23.10.2026" within a year. */
const holidayDates = (first: string, last: string) =>
  first === last
    ? swissDay(first)
    : first.slice(0, 4) === last.slice(0, 4)
      ? `${swissDay(first).slice(0, 6)}–${swissDay(last)}`
      : `${swissDay(first)}–${swissDay(last)}`;

async function openSettings(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Einstellungen');
  await expect(page.getByTestId('settings.year')).toHaveText(`Schuljahr ${roster.schoolYear}`);
}

/** The newest entry of the audit trail on the school admin's dashboard. */
async function newestAudit(page: Page, what: string): Promise<void> {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  const rows = page.getByTestId('people.dashboard.audit.row');
  await expect(rows).toHaveCount(1);
  await expect(rows.getByTestId('people.dashboard.audit.what')).toHaveText(what);
  await expect(rows.getByTestId('people.dashboard.audit.who')).toHaveText(karin.name);
}

test.describe('UJ-17 the school settings', () => {
  test('school name, short name and privacy notice: live in every header, on the login page and in the next email @UJ-17.S19 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    // A guardian's open app, to see the header change live.
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await expect(mirjam.getByTestId('shell.brand.school')).toHaveText(seed.school.shortName);

    await openSettings(page);
    const card = page.getByTestId('settings.school');
    await expect(card.getByTestId('settings.school.name.value')).toHaveText(seed.school.name);
    await expect(card.getByTestId('settings.school.short.value')).toHaveText(seed.school.shortName);
    await expect(card.getByTestId('settings.school.privacy.value')).toHaveText('keine');
    await shot('UJ-17.S19', 'SettingsSchool');

    // Abbrechen discards an edit.
    await card.getByTestId('settings.school.edit').click();
    await card.getByTestId('settings.school.name').fill('Freie Spiel-Schule');
    await card.getByTestId('settings.school.cancel').click();
    await expect(card.getByTestId('settings.school.name.value')).toHaveText(seed.school.name);

    // An address that does not start with https:// gets a field error; nothing is saved.
    await card.getByTestId('settings.school.edit').click();
    await card.getByTestId('settings.school.name').fill('Freie Spiel-Schule');
    await card.getByTestId('settings.school.short').fill('Spielschule');
    await card.getByTestId('settings.school.phone').fill('044 12');
    await card.getByTestId('settings.school.privacy').fill('http://www.example.ch/datenschutz');
    await card.getByTestId('settings.school.save').click();
    await expect(card.getByTestId('settings.school.privacy')).toHaveAccessibleDescription(
      /Die Adresse muss mit https:\/\/ beginnen\./,
    );
    await expect(card.getByTestId('settings.school.privacy')).toHaveAttribute('aria-invalid', 'true');
    await shot('UJ-17.S19', 'SettingsSchool');

    await expect(card.getByTestId('settings.school.phone')).toHaveAccessibleDescription(
      /Bitte eine Telefonnummer wie 044 012 34 56 eingeben\./,
    );
    await card.getByTestId('settings.school.phone').fill('044 012 34 56');
    await card.getByTestId('settings.school.privacy').fill('https://www.example.ch/datenschutz');
    await card.getByTestId('settings.school.save').click();
    await expect(card.getByTestId('settings.school.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.school.name.value')).toHaveText('Freie Spiel-Schule');
    await expect(card.getByTestId('settings.school.short.value')).toHaveText('Spielschule');
    await expect(card.getByTestId('settings.school.phone.value')).toHaveText('+41 44 012 34 56');
    await expect(card.getByTestId('settings.school.privacy.value')).toHaveText('https://www.example.ch/datenschutz');

    // The short name in the header of every open client, live.
    await expect(page.getByTestId('shell.brand.school')).toHaveText('Spielschule');
    await expect(mirjam.getByTestId('shell.brand.school')).toHaveText('Spielschule');
    await shot('UJ-17.S19', 'SettingsSchool');

    // The login page: the short name, and Datenschutz links to the address in a new tab.
    const visitor = await newPage();
    await visitor.goto('/login');
    await expect(visitor.getByTestId('auth.login.school')).toHaveText('Spielschule');
    const privacy = visitor.getByTestId('auth.login.privacy');
    await expect(privacy).toHaveText('Datenschutz');
    await expect(privacy).toHaveAttribute('href', 'https://www.example.ch/datenschutz');
    await expect(privacy).toHaveAttribute('target', '_blank');
    await shot('UJ-17.S19', 'Login', visitor);

    // The next email names the school by its short name.
    const before = (await mail.to(seed.people.mirjam.email)).length;
    await visitor.getByTestId('auth.login.email').fill(seed.people.mirjam.email);
    await visitor.getByTestId('auth.login.send').click();
    await expect(visitor).toHaveURL('/login/sent');
    await server.quiesce();
    const mails = await mail.to(seed.people.mirjam.email);
    expect(mails).toHaveLength(before + 1);
    expect(mails[0]!.subject).toBe('Dein Anmeldelink für Spielschule');

    // One audit row.
    await newestAudit(page, 'Einstellungen geändert: Schule');
  });

  test('school year and holidays: sorted by date, a single day once, incomplete entries left out @UJ-17.S20', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.calendar');
    await expect(card.getByTestId('settings.calendar.dates')).toHaveText(
      `${swissDay(calendar.firstDay)}–${swissDay(calendar.lastDay)}`,
    );
    await expect(card.getByTestId('settings.calendar.holiday.name')).toHaveText(calendar.holidays.map((h) => h.name));
    await expect(card.getByTestId('settings.calendar.holiday.dates')).toHaveText(
      calendar.holidays.map((h) => holidayDates(h.firstDay, h.lastDay)),
    );

    await card.getByTestId('settings.calendar.edit').click();
    await card.getByTestId('settings.calendar.first').fill('17.08.2026');
    await card.getByTestId('settings.calendar.last').fill('02.07.2027');
    // Pfingstmontag goes.
    await card.getByRole('group', { name: 'Pfingstmontag' }).getByTestId('settings.holiday.remove').click();
    await expect(card.getByRole('group', { name: 'Pfingstmontag' })).toHaveCount(0);
    // Schulentwicklungstag on one day (only Von), and two entries that are not saved.
    const rows = card.getByTestId('settings.holiday');
    const add = async (name: string, from: string) => {
      const count = await rows.count();
      await card.getByTestId('settings.holiday.add').click();
      await expect(rows).toHaveCount(count + 1);
      const row = rows.last();
      await expect(row.getByRole('group', { name: 'Neuer Eintrag' })).toBeVisible();
      await row.getByTestId('settings.holiday.name').fill(name);
      await row.getByTestId('settings.holiday.from').fill(from);
    };
    await add('Schulentwicklungstag', '13.11.2026');
    await add('', '20.11.2026');
    await add('Ohne Datum', '');
    await shot('UJ-17.S20', 'SettingsSchool');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('Gespeichert um 08:00');

    const expected = [
      ...calendar.holidays.filter((h) => h.name !== 'Pfingstmontag'),
      { name: 'Schulentwicklungstag', firstDay: '2026-11-13', lastDay: '2026-11-13' },
    ].sort((a, b) => a.firstDay.localeCompare(b.firstDay));
    await expect(card.getByTestId('settings.calendar.holiday.name')).toHaveText(expected.map((h) => h.name));
    await expect(card.getByTestId('settings.calendar.holiday.dates')).toHaveText(
      expected.map((h) => holidayDates(h.firstDay, h.lastDay)),
    );
    await expect(card.getByTestId('settings.calendar.holiday').nth(1)).toContainText('13.11.2026');
    await expect(card.getByTestId('settings.calendar.dates')).toHaveText('17.08.2026–02.07.2027');
    await shot('UJ-17.S20', 'SettingsSchool');

    await newestAudit(page, 'Einstellungen geändert: Schuljahr und Ferien');
  });

  test('sign-in methods and the login grade: the 6th-graders move from Ohne Login to Noch nicht eingeladen @UJ-17.S22', async ({
    page,
    shot,
  }) => {
    const sixth = roster.students.filter((s) => s.grade === 8);
    const byName = new Intl.Collator('de');
    const sixthNames = sixth
      .sort((a, b) => byName.compare(a.lastName, b.lastName) || byName.compare(a.firstName, b.firstName))
      .map((s) => s.name);
    const younger = roster.students.find((s) => s.grade === 7)!;
    expect(sixth).toHaveLength(4);

    await useSession(page, 'karin');
    // Before: nobody of the roster waits for a login of their own.
    await page.goto('/people?status=notInvited');
    await expect(page.getByTestId('people.list.empty')).toBeVisible();

    await openSettings(page);
    const card = page.getByTestId('settings.signin');
    const methods = card.getByTestId('settings.signin.method');
    await expect(methods.getByTestId('settings.signin.method.name')).toHaveText([
      'Link per E-Mail',
      'Microsoft-Konto der Schule',
      'Google-Konto',
    ]);
    await expect(methods.getByTestId('settings.signin.method.state')).toHaveText(['Aktiv', 'Aus', 'Aus']);
    await expect(card.getByTestId('settings.signin.grade.value')).toHaveText('9 · OS 7');

    await card.getByTestId('settings.signin.edit').click();
    // Link per E-Mail is always on: shown as active, with no switch.
    await expect(card.getByTestId('settings.signin.link')).toContainText('Link per E-Mail');
    await expect(card.getByTestId('settings.signin.link')).toContainText('Aktiv');
    await expect(card.getByTestId('settings.signin.link').getByRole('checkbox')).toHaveCount(0);
    await card.getByTestId('settings.signin.microsoft.switch').click();
    await card.getByTestId('settings.signin.google.switch').click();
    await expect(card.getByTestId('settings.signin.microsoft')).toBeChecked();
    await expect(card.getByTestId('settings.signin.google')).toBeChecked();
    await expect(card.getByTestId('settings.signin.grade')).toHaveValue('9');
    await card.getByTestId('settings.signin.grade').selectOption({ label: '8 · 6. Klasse' });
    await shot('UJ-17.S22', 'SettingsSchool');
    await card.getByTestId('settings.signin.save').click();
    await expect(card.getByTestId('settings.signin.saved')).toHaveText('Gespeichert um 08:00');
    await expect(methods.getByTestId('settings.signin.method.state')).toHaveText(['Aktiv', 'Aktiv', 'Aktiv']);
    await expect(card.getByTestId('settings.signin.grade.value')).toHaveText('8 · 6. Klasse');
    await shot('UJ-17.S22', 'SettingsSchool');

    // The 6th-graders are now a group to invite; younger pupils stay without a login.
    await page.goto('/people?status=notInvited');
    const list = page.getByTestId('people.list.row');
    await expect(list.getByTestId('people.list.name').locator('.sk-pp-name-main')).toHaveText(sixthNames);
    await expect(list.getByTestId('people.list.status.chip')).toHaveText(sixthNames.map(() => 'Noch nicht eingeladen'));
    await shot('UJ-17.S22', 'People');
    await page.goto('/people');
    await page.getByTestId('people.list.search').fill(younger.name);
    await expect(list).toHaveCount(1);
    await expect(list.getByTestId('people.list.status.chip')).toHaveText('Ohne Login');

    // The dashboard counts them among the people to invite.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page.getByTestId('people.dashboard.invitations.hint')).toHaveText(
      `${roster.notInvited + sixth.length} Personen noch nicht eingeladen`,
    );
    const audit = page.getByTestId('people.dashboard.audit.row');
    await expect(audit.getByTestId('people.dashboard.audit.what')).toHaveText('Einstellungen geändert: Anmeldung');
  });
});
