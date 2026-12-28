import type { Page } from '@playwright/test';
import {
  MealBillingMode,
  MealMenu,
  MealPeriod,
  MealWeekdaysBy,
} from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { officePhone } from '../../fixtures/lunch-staff';
import { LEO, at, childId, day, expectGuests, expectLines, key, mealCall, mealDay } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';

// UJ-03.S87 and E88 (slice 7B.6; REQ-CUST-OPS-003, REQ-CUST-OPS-004): the office enters the weekdays, a month costs a flat rate, and a school that bills the
// lunch elsewhere. Boards SettingsSchool, MealSubscription and Kitchen.

const MIRJAM = seed.people.mirjam.email;
/** The amounts of the story, for a single meal without a subscription and for one to five weekdays. */
const RATES = ['9.50', '40.00', '75.00', '105.00', '130.00', '150.00'];

/** Leo's lunch on Tuesday and Thursday from a day on, entered by the office without the form. */
async function enterLeo(office: Page, server: Server, studentId: string, firstDay = day(2027, 1, 14)): Promise<void> {
  await mealCall(office, server, 'subscribeMeals', {
    idempotencyKey: key(),
    studentId,
    plan: {
      weekdays: [2, 4],
      menu: MealMenu.MEAL_MENU_VEGETARIAN,
      period: MealPeriod.MEAL_PERIOD_YEAR,
      firstDay,
    },
  });
}

/** Weeks later her session is over: she signs in again, with the second factor she has. */
async function again(page: Page, server: Server, mail: Mail, who: 'andrea' | 'elena'): Promise<void> {
  storedFactor(server, who, seed.people[who].email);
  await signIn(page, server, mail, seed.people[who].email);
}

test.describe('UJ-03 the flat rate of the lunch', () => {
  test('the office enters the weekdays, and a month costs a flat rate whatever happens in it @UJ-03.S87 @phone', async ({
    page: mirjam,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2027-01-12T10:00:00+01:00');
    const [karin, andrea, elena] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await officePhone(karin, server, '+41260000100');
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.meals');
    await expect(card).toContainText('Familie und Sekretariat');
    await expect(card).toContainText('Pro Mahlzeit');
    await card.getByTestId('settings.meals.edit').click();
    await card.getByTestId(`settings.meals.by-${MealWeekdaysBy.MEAL_WEEKDAYS_BY_OFFICE}`).check();
    await card.getByTestId(`settings.meals.mode-${MealBillingMode.MEAL_BILLING_MODE_FLAT}`).check();
    await card.getByTestId('settings.meals.save').click();
    await expect(card).toContainText('Bitte für jede Anzahl Wochentage einen Betrag wie 75.00 angeben');
    for (const [n, amount] of RATES.entries()) {
      await card.getByTestId(`settings.meals.rate-${n}`).fill(amount);
      await card.getByTestId(`settings.meals.staffRate-${n}`).fill(n === 0 ? '9.50' : '30.00');
    }
    await expect(card).toContainText('Mit der Pauschale ändern Absenzen, Feiertage und einzelne Tage keine Rechnung.');
    await expect(card).toContainText('Ein Monat, der schon begonnen hat, bleibt, wie er verrechnet ist.');
    await card.getByTestId('settings.meals.billingFrom').selectOption({ label: 'Februar 2027' });
    await shot('UJ-03.S87', 'SettingsSchool', karin);
    await card.getByTestId('settings.meals.save').click();
    await expect(card.getByTestId('settings.meals.saved')).toHaveText('Gespeichert um 10:00');
    await expect(card).toContainText('Pauschale pro Monat ab Februar 2027: CHF 40.00, CHF 75.00');

    // Mirjam cannot sign Leo up: the office does, and she is told.
    await signInByLink(mirjam, server, mail, MIRJAM);
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(mirjam.getByTestId('meals.none')).toContainText('Leo');
    await expect(mirjam.getByTestId('meals.subscribe')).toHaveCount(0);
    await useSession(andrea, 'andrea');
    await andrea.goto('/meals');
    await andrea.getByTestId('meals.list.add').click();
    await andrea.getByTestId('meals.add.student').selectOption({ label: 'Leo Keller · 3./4. Klasse' });
    await andrea.getByTestId('meals.form.day-2').check();
    await andrea.getByTestId('meals.form.day-4').check();
    await andrea.getByTestId('meals.form.menu-2').click();
    await andrea.getByTestId('meals.form.first').fill('14.01.2027');
    await expect(andrea.getByTestId('meals.form.cost')).toContainText('Pauschale CHF 75.00 pro Monat ab Februar 2027');
    await andrea.getByTestId('meals.form.save').click();
    await expect(andrea.getByTestId('meals.saved')).toBeVisible();

    // The office changes a day after the deadline too, and its page says so.
    await expect(andrea.getByTestId('meals.days.help')).toContainText('auch noch nach dem Annahmeschluss um 08:00');

    const note = mirjam.getByTestId('meals.byOffice');
    await expect(mirjam.getByTestId('meals.subscription')).toContainText('Dienstag, Donnerstag');
    await expect(note).toContainText('Die Wochentage trägt das Sekretariat ein.');
    // Until when, and what it does to the price, stands once, under the single days.
    await expect(mirjam.getByTestId('meals.days.help')).toContainText('bis 08:00 am selben Tag ab oder an');
    await expect(note).not.toContainText('08:00');
    await expect(note.getByTestId('meals.byOffice.call')).toHaveAttribute('href', 'tel:+41260000100');
    await expect(mirjam.getByTestId('meals.edit')).toHaveText('Menü ändern');
    await expect(mirjam.getByTestId('meals.subscription')).toContainText('Preis ab Februar 2027');
    await expectLines(mirjam, [
      'Mittagstisch Dienstag, Schuljahr | 19.01.2027–26.01.2027 · 2 × CHF 9.50 | CHF 19.00',
      'Mittagstisch Donnerstag, Schuljahr | 14.01.2027–28.01.2027 · 3 × CHF 9.50 | CHF 28.50',
    ]);
    await shot('UJ-03.S87', 'MealSubscription', mirjam);

    // February: a cancelled Tuesday, a single Monday, and a weekday more from the 15th.
    await server.clock.set('2027-02-01T09:00:00+01:00');
    await server.quiesce();
    await signInByLink(mirjam, server, mail, MIRJAM);
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(mirjam.getByTestId('meals.bill')).toContainText('2 Wochentage · CHF 75.00');
    await mealDay(mirjam, '09.02.2027').getByTestId('meals.day.cancel').click();
    await expect(mealDay(mirjam, '09.02.2027')).toContainText('Abgemeldet');
    await expect(mirjam.getByTestId('meals.extra.help')).toHaveText(
      'Eine einzelne Mahlzeit ist in der Pauschale inbegriffen.',
    );
    await mirjam.getByTestId('meals.extra.date').fill('08.02.2027');
    await mirjam.getByTestId('meals.extra.add').click();
    await expect(mealDay(mirjam, '08.02.2027')).toContainText('Angemeldet');
    await again(andrea, server, mail, 'andrea');
    await andrea.goto('/meals');
    await andrea.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    await andrea.getByTestId('meals.edit').click();
    await andrea.getByTestId('meals.form.day-1').check();
    // February costs what its first lunch day says: the form names the month from which the new amount holds.
    await andrea.getByTestId('meals.form.first').fill('15.02.2027');
    await expect(andrea.getByTestId('meals.form.cost')).toContainText('Pauschale CHF 105.00 pro Monat ab März 2027');
    await andrea.getByTestId('meals.form.save').click();
    await expect(andrea.getByTestId('meals.saved')).toBeVisible();
    await expect(mirjam.getByTestId('meals.planned')).toContainText('Montag, Dienstag, Donnerstag');
    await expect(mirjam.getByTestId('meals.bill.total')).toHaveText('CHF 122.50');
    // She was told of what the office entered and of the change, not of what she did herself.
    await mirjam.goto('/notifications');
    await expect(mirjam.getByTestId('notifications.entry.what')).toHaveText([
      'Das Mittagstisch-Abo von Leo ändert ab Mo 15.02.2027: Montag, Dienstag, Donnerstag.',
      'Leo ist ab Do 14.01.2027 für den Mittagstisch angemeldet: Dienstag, Donnerstag.',
    ]);

    // The kitchen counts him on exactly the days on which he eats.
    await again(elena, server, mail, 'elena');
    const eats = async (d: number) =>
      (await mealCall(elena, server, 'getKitchenDay', { day: day(2027, 2, d) })).guests.map((g) => g.name).join();
    for (const [d, who] of [
      [2, LEO.name],
      [8, LEO.name],
      [9, ''],
      [15, LEO.name],
      [16, LEO.name],
      [17, ''],
    ] as const)
      expect(await eats(d), `the kitchen on 2027-02-${d}`).toBe(who);
    await server.clock.set('2027-02-08T07:00:00+01:00');
    await server.quiesce();
    await again(elena, server, mail, 'elena');
    await elena.goto('/kitchen');
    await expectGuests(elena, [LEO.name]);
    await shot('UJ-03.S87', 'Kitchen', elena);

    await server.clock.set('2027-03-01T09:00:00+01:00');
    await server.quiesce();
    await signInByLink(mirjam, server, mail, MIRJAM);
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(mirjam.getByTestId('meals.bill.line').filter({ hasText: 'Pauschale' })).toHaveText([
      /Pauschale Februar 2027\s*2 Wochentage · CHF 75\.00\s*CHF 75\.00/,
      /Pauschale März 2027\s*3 Wochentage · CHF 105\.00\s*CHF 105\.00/,
    ]);
  });

  test('a school that bills elsewhere shows no price, and says so before it is saved @UJ-03.E88', async ({
    page: mirjam,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    const [karin, andrea] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await useSession(andrea, 'andrea');
    await signInByLink(mirjam, server, mail, MIRJAM);
    const leo = await childId(mirjam, server, LEO.firstName);
    await enterLeo(andrea, server, leo, day(2026, 12, 1));
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.meals');
    await card.getByTestId('settings.meals.edit').click();
    await card.getByTestId(`settings.meals.mode-${MealBillingMode.MEAL_BILLING_MODE_NONE}`).check();
    await expect(card.getByTestId('settings.meals.mode.none.help')).toHaveText(
      'Schulkern verrechnet den Mittagstisch nicht. Familien und Personal sehen keine Preise und keine Rechnung.',
    );
    await shot('UJ-03.E88', 'SettingsSchool', karin);
    await card.getByTestId('settings.meals.save').click();
    await expect(card).toContainText('Nicht in Schulkern ab Dezember 2026');

    await server.clock.set('2026-12-01T10:00:00+01:00');
    await server.quiesce();
    await signInByLink(mirjam, server, mail, MIRJAM);
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(mirjam.getByTestId('meals.subscription')).toContainText('Dienstag, Donnerstag');
    await expect(mirjam.getByTestId('meals.bill')).toHaveCount(0);
    await expect(mirjam.locator('main')).not.toContainText('CHF');
    await mirjam.getByTestId('meals.edit').click();
    await expect(mirjam.getByTestId('meals.form.cost')).toHaveText('2 Mahlzeiten pro Woche');
    await mirjam.getByTestId('meals.form.cancel').click();
    await shot('UJ-03.E88', 'MealSubscription', mirjam);
    expect((await mealCall(mirjam, server, 'getFamilyMeals', {})).children.flatMap((c) => c.lines)).toEqual([]);
  });
});
