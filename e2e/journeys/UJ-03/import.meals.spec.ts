import type { Page } from '@playwright/test';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { LEO, NORA, SITES, at, childId, day, key, lunchSites, mealCall } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';
import { currentCode } from '../../fixtures/totp';

// UJ-03.S14 and E13 (slice 3A.7): the school admin brings the subscriptions of an older list in once; it knows only the number of meals
// per week, so the guardians or the office confirm the weekdays. Boards MealImport, MealSubscription and Kitchen.

const student = (name: string) => seed.roster.students.find((s) => s.name === name)!;
const MAEL = student('Mael Wyss');
const MARA = student('Mara Egli');
const SANDRA = seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!;
const FILE = [
  'external_id;meals_per_week;period;discount_percent;discount_reason;site',
  `${LEO.externalId};2;MONTH;0;;${SITES.spielhausen}`,
  `${NORA.externalId};3;YEAR;12;Familienrabatt;${SITES.spielhausen}`,
  `${MAEL.externalId};1;QUARTER;0;;${SITES.lernwil}`,
  `${MARA.externalId};4;YEAR;0;;${SITES.lernwil}`,
];

/** The school of S14: two sites with their lunch days, and the periods Schuljahr, Monat and Quartal. */
async function school(admin: Page, server: Server): Promise<void> {
  await lunchSites(admin, server);
  const settings = (await mealCall(admin, server, 'getMealSettings', {})).settings!;
  await mealCall(admin, server, 'saveMealSettings', {
    idempotencyKey: key(),
    settings: {
      ...settings,
      periods: [MealPeriod.MEAL_PERIOD_YEAR, MealPeriod.MEAL_PERIOD_MONTH, MealPeriod.MEAL_PERIOD_QUARTER],
    },
  });
}

async function upload(page: Page, lines: readonly string[]): Promise<void> {
  await page.getByTestId('mealImport.input').setInputFiles({
    name: 'meal_subscriptions.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from(lines.join('\n') + '\n'),
  });
}

/** Imports the checked file: subscriptions for a whole school, so the server asks for a fresh second factor. */
async function commit(page: Page, server: Server): Promise<void> {
  await page.getByTestId('mealImport.commit').click();
  const { secret } = storedFactor(server, 'karin', seed.people.karin.email);
  await page.getByTestId('shell.stepUp.code').fill(await currentCode(server, secret));
  await page.getByTestId('shell.stepUp.submit').click();
}

const counts = async (page: Page, added: string, present: string, errors: string) => {
  await expect(page.getByTestId('mealImport.count.new')).toHaveText(added);
  await expect(page.getByTestId('mealImport.count.present')).toHaveText(present);
  await expect(page.getByTestId('mealImport.count.errors')).toHaveText(errors);
};

test.describe('UJ-03 the import of the lunch subscriptions', () => {
  test('a dry run, the import, and the weekdays confirmed @UJ-03.S14 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2027-01-11T09:00');
    await useSession(page, 'karin');
    await school(page, server);
    await page.goto('/settings');
    await page.getByTestId('settings.meals.import').click();
    const template = page.waitForEvent('download');
    await page.getByTestId('mealImport.template').click();
    expect((await template).suggestedFilename()).toBe('meal_subscriptions.csv');
    await upload(page, FILE);
    await counts(page, '3', '0', '1');
    const issue = page.getByTestId('mealImport.issue');
    for (const text of [`Wochentage: höchstens 3 am Standort ${SITES.lernwil}`, MARA.name, '5', 'meals_per_week'])
      await expect(issue).toContainText(text);
    await shot('UJ-03.S14', 'MealImport');
    await commit(page, server);
    await expect(page.getByTestId('mealImport.new')).toHaveText([
      /Leo Keller\s*Spielhausen · Montag, Dienstag · pro Monat\s*Wochentage bestätigen/,
      new RegExp(
        String.raw`${NORA.name}\s*Spielhausen · Montag, Dienstag, Donnerstag · Schuljahr · 12 % Ermässigung, Familienrabatt`,
      ),
      /Mael Wyss\s*Lernwil · Montag · pro Quartal/,
    ]);

    // Mirjam moves Leo to Tuesday and Thursday, Sandra confirms Mael's Monday: both warnings are gone.
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/meals');
    await mirjam.getByRole('button', { name: LEO.firstName }).click();
    await expect(mirjam.getByTestId('meals.confirm')).toContainText(
      '«2 Mahlzeiten pro Woche». Stimmen Montag und Dienstag?',
    );
    await shot('UJ-03.S14', 'MealSubscription', mirjam);
    await mirjam.getByTestId('meals.confirm.change').click();
    await mirjam.getByTestId('meals.form.day-1').click();
    await mirjam.getByTestId('meals.form.day-4').click();
    await mirjam.getByTestId('meals.form.save').click();
    await expect(mirjam.getByTestId('meals.confirm')).toHaveCount(0);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/meals');
    await expect(sandra.getByTestId('meals.confirm')).toContainText('«1 Mahlzeit pro Woche». Stimmt Montag?');
    await sandra.getByTestId('meals.confirm.yes').click();
    await expect(sandra.getByTestId('meals.confirm')).toHaveCount(0);

    // The office's list, limited to the open ones, holds only Nora; all three eat, and nobody was told.
    await page.getByTestId('mealImport.toList').click();
    await expect(page.getByTestId('meals.list.row')).toHaveCount(3);
    await page.getByTestId('meals.list.unconfirmed').check();
    await expect(page.getByTestId('meals.list.row')).toHaveCount(1);
    await expect(page.getByTestId('meals.list.row')).toContainText(NORA.name);
    // Karin adds a meal for Leo afterwards: Mirjam hears of that one, and never of the import.
    await mealCall(page, server, 'addMeal', {
      idempotencyKey: key(),
      studentId: await childId(mirjam, server, LEO.firstName),
      day: day(2027, 1, 25),
      menu: MealMenu.MEAL_MENU_STANDARD,
    });
    await server.quiesce();
    await mirjam.goto('/notifications');
    await expect(mirjam.getByTestId('notifications.entry')).toHaveCount(1);
    await expect(mirjam.getByTestId('notifications.entry')).toContainText('Mo 25.01.2027');
    await at(server, '2027-01-18T07:00');
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Montag, 18.01.2027');
    await expect(elena.getByTestId('kitchen.guest').filter({ hasText: NORA.name })).toBeVisible();
    await shot('UJ-03.S14', 'Kitchen', elena);
  });

  test('the same file again with two more errors @UJ-03.E13', async ({ page, server, shot }) => {
    await at(server, '2027-01-11T09:00');
    await useSession(page, 'karin');
    await school(page, server);
    await page.goto('/meals/import');
    await upload(page, FILE);
    await commit(page, server);
    await expect(page.getByTestId('mealImport.added')).toHaveText('3 Abos angelegt');
    await page.goto('/meals/import');
    await upload(page, [
      ...FILE,
      `S-9999;2;YEAR;0;;${SITES.lernwil}`,
      `${LEO.externalId};2;WEEK;0;;${SITES.spielhausen}`,
    ]);
    await counts(page, '0', '3', '3');
    await expect(page.getByTestId('mealImport.issue')).toHaveText([
      ...[LEO.name, NORA.name, MAEL.name].map(
        (name, i) => new RegExp(`Schon vorhanden\\s*Das vorhandene Abo bleibt unverändert\\.\\s*${name}\\s*${i + 2}`),
      ),
      /Wochentage: höchstens 3 am Standort Lernwil\s*Mara Egli\s*5\s*meals_per_week/,
      /Kind S-9999 unbekannt\s*S-9999\s*6\s*external_id/,
      /Periode WEEK gibt es nicht\s*Leo Keller\s*7\s*period/,
    ]);
    await expect(page.getByTestId('mealImport.commit')).toHaveCount(0);
    await expect(page.getByTestId('mealImport.hint')).toHaveText('In dieser Datei ist nichts Neues.');
    await shot('UJ-03.E13', 'MealImport');
    expect((await mealCall(page, server, 'listMealSubscriptions', {})).rows).toHaveLength(3);
  });
});
