import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  LEO,
  NORA,
  at,
  day,
  expectGuests,
  expectLines,
  key,
  mealCall,
  mealDay,
  subscribeLeo,
} from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.S11 and E16: the lunch alone (core + meals, slice 3A.1). Mirjam subscribes Leo, cancels one meal before and one after the
// cutoff, the month costs its flat rate, and Thomas takes the month back; the kitchen follows live. Boards MealSubscription and Kitchen.

const VEGETARIAN = 'kitchen.total-2';
const REASON = 'Kind krank, Mutter hat angerufen';
const NOVEMBER = 'Pauschale November 2026 | 2 Wochentage | CHF 75.00';

test.describe('UJ-03 the lunch alone', () => {
  test('a subscription, a meal cancelled before and after the cutoff, and Kulanz @UJ-03.S11 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await page.goto('/');
    await page.getByTestId('shell.nav.meals').click();

    // Nora has none; Leo gets Tuesday and Thursday, vegetarian, from 3 November.
    await page.getByTestId('meals.child').filter({ hasText: NORA.firstName }).click();
    await expect(page.getByTestId('meals.none')).toContainText(`${NORA.firstName} hat kein Abo für den Mittagstisch.`);
    await page.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await page.getByTestId('meals.subscribe').click();
    await page.getByTestId('meals.form.day-2').check();
    await page.getByTestId('meals.form.day-4').check();
    await page.getByTestId('meals.form.menu-2').click();
    await page.getByTestId('meals.form.first').fill('03.11.2026');
    await expect(page.getByTestId('meals.form.cost')).toHaveText(
      '2 Mahlzeiten pro Woche · Pauschale CHF 75.00 pro Monat ab November 2026',
    );
    await shot('UJ-03.S11', 'MealSubscription');
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.subscription')).toContainText('ab 03.11.2026');
    await expectLines(page, [NOVEMBER]);
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');

    // Tuesday 07:40, before the cutoff: the kitchen loses Leo live, nothing is credited.
    await at(server, '2026-11-10T07:40');
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.over')).toHaveText('Küche · Heute');
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Dienstag, 10.11.2026');
    await expect(elena.getByTestId(VEGETARIAN)).toHaveText('1');
    await expectGuests(elena, [LEO.name]);
    await shot('UJ-03.S11', 'Kitchen', elena);
    // More than a week has passed since she signed in: she signs in again.
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await page.goto('/meals');
    const tuesday = mealDay(page, '10.11.2026');
    await tuesday.getByTestId('meals.day.cancel').click();
    await expect(tuesday).toContainText('um 07:40 abgemeldet');
    await expect(tuesday).toContainText('Abgemeldet');
    await expect(elena.getByTestId(VEGETARIAN)).toHaveText('0');
    await expect(elena.getByTestId('kitchen.nobody')).toBeVisible();
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');

    // Thursday 08:30, after the cutoff: the count drops live too, the bill stays as it is.
    // The kitchen's page stayed open over night: it shows the new day by itself.
    await at(server, '2026-11-12T08:30');
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Donnerstag, 12.11.2026');
    await expect(elena.getByTestId(VEGETARIAN)).toHaveText('1');
    await page.reload();
    const thursday = mealDay(page, '12.11.2026');
    await thursday.getByTestId('meals.day.cancel').click();
    await expect(thursday).toContainText('um 08:30 abgemeldet');
    await expect(thursday).toContainText('Nach 08:00 abgemeldet');
    await expect(elena.getByTestId(VEGETARIAN)).toHaveText('0');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');

    // Thomas takes the month back with a reason, which Mirjam never reads.
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.getByTestId('shell.nav.meals').click();
    await expect(thomas.getByTestId('meals.list.title')).toHaveText('1 Abo');
    await thomas.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    await thomas.getByTestId('meals.month.waive').click();
    await expect(thomas.getByTestId('meals.waive.told')).toHaveText('Mirjam Keller wird informiert.');
    await shot('UJ-03.S11', 'MealSubscription', thomas);
    await thomas.getByTestId('meals.waive.reason').fill(REASON);
    await thomas.getByTestId('meals.waive.save').click();
    await expect(thomas.getByTestId('meals.note')).toHaveText('Der Monat wird nicht verrechnet.');

    await expectLines(page, [NOVEMBER, 'Kulanz | November 2026 | −CHF 75.00']);
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 0.00');
    await shot('UJ-03.S11', 'MealSubscription');
    await page.getByTestId('shell.bell').click();
    const notice = page.getByTestId('notifications.entry').first();
    await expect(notice).toContainText(`Der Mittagstisch von ${LEO.firstName} im November 2026 wird nicht verrechnet.`);
    await expect(notice).not.toContainText(REASON);

    // The audit trail holds who, the month and the reason. No absence exists: the menu has none.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/audit');
    const entry = karin.getByTestId('audit.row').first();
    await expect(entry).toContainText(seed.people.thomas.name);
    await expect(entry).toContainText('Ausnahme');
    await expect(entry.getByTestId('audit.change')).toHaveText(
      'Mittagstisch 11.2026, Pauschale nicht verrechnet (−CHF 75.00)',
    );
    await expect(entry.getByTestId('audit.reason')).toContainText(REASON);
    await expect(page.locator('.sk-menu a')).toHaveText(['Start', /Mittag/, 'Termine']);
  });

  test('Kulanz without a reason changes nothing, and only finance and the school admin give it @UJ-03.E16', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    const studentId = await subscribeLeo(page, server);
    await at(server, '2026-11-12T08:30');
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    const thursday = day(2026, 11, 12);
    await mealCall(page, server, 'cancelMeal', { idempotencyKey: key(), studentId, day: thursday });

    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    await thomas.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    await thomas.getByTestId('meals.month.waive').click();
    await thomas.getByTestId('meals.waive.save').click();
    await expect(thomas.getByTestId('meals.waive.form')).toContainText('Bitte eine Begründung angeben.');
    await expect(thomas.getByTestId('meals.waive.reason')).toHaveAttribute('aria-invalid', 'true');
    await shot('UJ-03.E16', 'MealSubscription', thomas);
    await expect(thomas.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');

    // The server refuses the same, and everyone who does not own the rule.
    const waive = (who: typeof page, reason: string) =>
      codeOf(mealCall(who, server, 'waiveMealMonth', { idempotencyKey: key(), studentId, month: thursday, reason }));
    expect(await waive(thomas, ' ')).toBe(GrpcStatus.INVALID_ARGUMENT);
    expect(await waive(page, 'x')).toBe(GrpcStatus.PERMISSION_DENIED);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    expect(await waive(andrea, 'x')).toBe(GrpcStatus.PERMISSION_DENIED);

    // Thomas adds a meal afterwards: Mirjam hears of that one and of nothing else.
    const friday = day(2026, 11, 13);
    await mealCall(thomas, server, 'addMeal', { idempotencyKey: key(), studentId, day: friday, menu: 1 });
    await server.quiesce();
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry')).toHaveCount(1);
    await expect(page.getByTestId('notifications.entry')).toContainText('Fr 13.11.2026');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/audit');
    // The trail has the meal Thomas added, and nothing of a waiver.
    await expect(
      karin.getByTestId('audit.row').filter({ hasText: 'Mittagessen am 13.11.2026 angemeldet' }),
    ).toHaveCount(1);
    await expect(karin.getByTestId('audit.row').filter({ hasText: 'nicht verrechnet' })).toHaveCount(0);
  });
});
