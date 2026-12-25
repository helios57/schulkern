import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { Page } from '@playwright/test';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the next school year while the current one runs (slice 1D.19, REQ-CUST-GOV-024; board
// SettingsSchool). The school admin creates the school year after the current one, picks between the two
// years and changes the next one until it begins. The staff the setup project signed in use their
// sessions (useSession).

const calendar = seed.calendar;
const settings = SettingsServiceDefinition;

/** dd.MM.yyyy of an ISO day ("2026-08-17" → "17.08.2026"). */
const swissDay = (iso: string) => iso.split('-').reverse().join('.');

async function openSettings(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await expect(page.getByTestId('settings.calendar')).toBeVisible();
}

/** The dates of the year the card shows. */
const dates = (page: Page) => page.getByTestId('settings.calendar').getByTestId('settings.calendar.dates');

/** One raw call that saves a calendar, and its status. */
async function saveYear(
  page: Page,
  server: Server,
  yearId: string,
  first: [number, number, number],
  last: [number, number, number],
) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const current = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    const day = ([year, month, d]: [number, number, number]) => ({ year, month, day: d });
    return await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: current.settings!.version,
        section: {
          $case: 'calendar',
          calendar: { yearId, firstDay: day(first), lastDay: day(last), holidays: [], released: false },
        },
      }),
    ).then(
      () => GrpcStatus.OK,
      (error: { code?: GrpcStatus; message?: string }) => `${error.code}:${error.message}`,
    );
  } finally {
    rpc.close();
  }
}

test.describe('UJ-17 the next school year', () => {
  test('the school admin creates 2027/28 while 2026/27 runs and changes it @UJ-17.S84 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openSettings(page);
    const other = await newPage();
    await useSession(other, 'karin');
    await openSettings(other);

    const card = page.getByTestId('settings.calendar');
    // Before: only the current year, and the way to create the next one.
    await expect(dates(page)).toHaveText(`${swissDay(calendar.firstDay)}–${swissDay(calendar.lastDay)}`);
    await expect(card.getByTestId('settings.calendar.view.next')).toHaveCount(0);
    await shot('UJ-17.S84', 'SettingsSchool');

    await card.getByTestId('settings.calendar.create').click();
    await expect(card.getByTestId('settings.calendar.creating')).toHaveText(
      'Neues Schuljahr: Es beginnt nach dem letzten Schultag des laufenden Schuljahrs. Bis zu seinem ersten Tag lässt es sich ändern.',
    );
    await card.getByTestId('settings.calendar.first').fill('16.08.2027');
    await card.getByTestId('settings.calendar.last').fill('31.07.2028');
    await card.getByTestId('settings.holiday.add').click();
    const row = card.getByTestId('settings.holiday').last();
    await row.getByTestId('settings.holiday.name').fill('Herbstferien');
    await row.getByTestId('settings.holiday.from').fill('11.10.2027');
    await row.getByTestId('settings.holiday.to').fill('22.10.2027');
    await shot('UJ-17.S84', 'SettingsSchool');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('Gespeichert um 08:00');

    // Both years are offered; the next one is shown, the current one is unchanged, the button is gone.
    const choice = (testId: string) => card.getByTestId(`settings.calendar.view.${testId}`);
    await expect(choice('current')).toHaveText('Laufendes Schuljahr');
    await expect(choice('next')).toHaveText('Nächstes Schuljahr');
    await expect(choice('next')).toHaveAttribute('aria-pressed', 'true');
    await expect(card.getByTestId('settings.calendar.create')).toHaveCount(0);
    await expect(card.getByTestId('settings.calendar.label')).toHaveText('Schuljahr 2027/28');
    await expect(dates(page)).toHaveText('16.08.2027–31.07.2028');
    await expect(card.getByTestId('settings.calendar.holiday.name')).toHaveText(['Herbstferien']);
    await expect(card.getByTestId('settings.calendar.holiday.dates')).toHaveText(['11.10.–22.10.2027']);
    await shot('UJ-17.S84', 'SettingsSchool');
    await choice('current').click();
    await expect(dates(page)).toHaveText(`${swissDay(calendar.firstDay)}–${swissDay(calendar.lastDay)}`);
    await expect(card.getByTestId('settings.calendar.holiday.name')).toHaveText(calendar.holidays.map((h) => h.name));
    await expect(page.getByTestId('settings.year')).toHaveText(`Schuljahr ${seed.roster.schoolYear}`);

    // The second window of the same admin follows live.
    await expect(other.getByTestId('settings.calendar.view.next')).toBeVisible();

    // The next year changes until it begins.
    await choice('next').click();
    await card.getByTestId('settings.calendar.edit').click();
    await card.getByTestId('settings.calendar.first').fill('17.08.2027');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('Gespeichert um 08:00');
    await expect(dates(page)).toHaveText('17.08.2027–31.07.2028');
    await expect(card.getByTestId('settings.calendar.holiday.name')).toHaveText(['Herbstferien']);

    // Two audit rows, and nobody is told.
    await page.getByTestId('shell.nav.overview').click();
    await expect(page).toHaveURL('/overview');
    await expect(page.getByTestId('people.dashboard.audit.what')).toHaveText([
      'Einstellungen geändert: Schuljahr und Ferien',
      'Einstellungen geändert: Schuljahr und Ferien',
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);
  });

  test('a next year that begins too early is refused, a second one and the other roles are refused @UJ-17.E65', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openSettings(page);
    const card = page.getByTestId('settings.calendar');
    await card.getByTestId('settings.calendar.create').click();
    await card.getByTestId('settings.calendar.first').fill(swissDay(calendar.lastDay));
    await card.getByTestId('settings.calendar.last').fill('31.07.2028');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.locator('sk-field').getByRole('alert')).toHaveText(
      'Das Schuljahr überschneidet sich mit einem anderen Schuljahr. Der erste Schultag des nächsten Schuljahrs muss nach dem letzten Schultag des laufenden liegen.',
    );
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('');
    await shot('UJ-17.E65', 'SettingsSchool');
    // Nothing was saved: after a reload there is still no next year.
    await page.reload();
    await expect(card.getByTestId('settings.calendar.view.next')).toHaveCount(0);
    await expect(card.getByTestId('settings.calendar.create')).toBeVisible();
    await expect(dates(page)).toHaveText(`${swissDay(calendar.firstDay)}–${swissDay(calendar.lastDay)}`);
    await card.getByTestId('settings.calendar.create').click();
    await card.getByTestId('settings.calendar.first').fill('16.08.2027');
    await card.getByTestId('settings.calendar.last').fill('31.07.2028');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.getByTestId('settings.calendar.saved')).toHaveText('Gespeichert um 08:00');
    await expect(card.getByTestId('settings.calendar.view.next')).toHaveAttribute('aria-pressed', 'true');

    // The running year cannot be extended into the next one: the refusal is next to its last day.
    await card.getByTestId('settings.calendar.view.current').click();
    await card.getByTestId('settings.calendar.edit').click();
    await card.getByTestId('settings.calendar.last').fill('20.08.2027');
    await card.getByTestId('settings.calendar.save').click();
    await expect(card.locator('sk-field').getByRole('alert')).toHaveText(
      'Der letzte Schultag reicht in das nächste Schuljahr. Bitte ein Datum vor dessen erstem Schultag wählen.',
    );
    await shot('UJ-17.E65', 'SettingsSchool');
    await card.getByTestId('settings.calendar.cancel').click();
    await page.reload();
    await expect(card.getByTestId('settings.calendar.dates')).toHaveText(
      `${swissDay(calendar.firstDay)}–${swissDay(calendar.lastDay)}`,
    );

    // A second year ahead is refused by the server; the other roles are not allowed to create one.
    expect(await saveYear(page, server, '', [2028, 8, 14], [2029, 7, 31])).toBe(
      `${GrpcStatus.INVALID_ARGUMENT}:next_year_exists`,
    );
    const next = (await firstValueFromSettings(page, server)).nextCalendar!.yearId;
    for (const who of ['andrea', 'lukas', 'mirjam'] as const) {
      const person = await newPage();
      if (who === 'andrea' || who === 'lukas') await useSession(person, who);
      else await signInByLink(person, server, mail, seed.people[who].email);
      expect(await saveYear(person, server, next, [2027, 8, 17], [2028, 7, 31])).toMatch(
        new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`),
      );
    }
    await page.reload();
    await expect(card.getByTestId('settings.calendar.view.next')).toBeVisible();
    await card.getByTestId('settings.calendar.view.next').click();
    await expect(card.getByTestId('settings.calendar.label')).toHaveText('Schuljahr 2027/28');
    await expect(card.getByTestId('settings.calendar.dates')).toHaveText('16.08.2027–31.07.2028');
  });
});

async function firstValueFromSettings(page: Page, server: Server) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}))).settings!;
  } finally {
    rpc.close();
  }
}
