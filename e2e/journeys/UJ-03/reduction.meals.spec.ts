import { GrpcStatus } from 'nggorpc';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  LEO,
  NORA,
  SITES,
  at,
  childId,
  day,
  expectGuests,
  expectLines,
  key,
  lunchSites,
  mealCall,
  mealDay,
  subscribeLeo,
} from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.S13, S15 and E14 (slice 3A.3): a reduction with a reason, a start and an end inside the month. Boards MealSubscription and
// Kitchen.

const REASON = 'Familienrabatt, Vereinbarung Schulleitung';
const NOVEMBER = 'Mittagstisch November 2026 | Dienstag, Donnerstag · 8 × CHF 9.50 | CHF 76.00';

test.describe('UJ-03 a reduction and a part of the month', () => {
  test('12 % from 17 November on @UJ-03.S13 @phone', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-11-13T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await lunchSites(karin, server);

    await useSession(page, 'thomas');
    await page.goto('/meals');
    await page.getByTestId('meals.list.add').click();
    await page.getByTestId('meals.add.student').selectOption({ label: `${NORA.name} · ${NORA.class}` });
    await page.getByTestId('meals.form.site').selectOption({ label: SITES.spielhausen });
    await page.getByTestId('meals.form.day-2').check();
    await page.getByTestId('meals.form.day-4').check();
    await page.getByTestId('meals.form.menu-2').click();
    await page.getByTestId('meals.form.first').fill('17.11.2026');
    await page.getByTestId('meals.form.period').selectOption({ label: 'pro Monat' });
    await page.getByTestId('meals.form.discount').fill('12');
    await page.getByTestId('meals.form.discount.reason').fill(REASON);
    await expect(page.getByTestId('meals.form.cost')).toHaveText(
      '2 Mahlzeiten pro Woche · 4 von 8 Mahlzeiten · pro Monat: 4 × CHF 9.50 = CHF 38.00 · mit 12 % Ermässigung CHF 33.45',
    );
    await expect(page.getByTestId('meals.form.told')).toHaveText('Mirjam Keller wird informiert.');
    await shot('UJ-03.S13', 'MealSubscription');
    await page.getByTestId('meals.form.save').click();
    await expectLines(page, [
      'Mittagstisch November 2026 | 4 von 8 Mahlzeiten · 4 × CHF 9.50 = CHF 38.00 | 12 % Ermässigung (−CHF 4.55) | CHF 33.45',
    ]);
    await expect(page.getByTestId('meals.subscription')).toContainText(`12 % · ${REASON}`);

    // His list, limited to Spielhausen and searched for Nora, shows her with the reduction.
    if (await page.getByTestId('meals.back').isVisible()) await page.getByTestId('meals.back').click();
    await page.getByTestId('meals.list.site').selectOption({ label: SITES.spielhausen });
    await page.getByTestId('meals.list.search').fill(NORA.firstName);
    const row = page.getByTestId('meals.list.row');
    await expect(row).toHaveCount(1);
    await expect(row).toContainText('2 Mahlzeiten pro Woche');
    await expect(row).toContainText('12 % Ermässigung');

    // The reduction is audited with its reason; Mirjam is told without it and reads her line.
    await karin.goto('/audit');
    const entry = karin.getByTestId('audit.row').filter({ hasText: 'Ermässigung beim Mittagstisch: 0 % → 12 %' });
    await expect(entry.getByTestId('audit.reason')).toContainText(REASON);
    const mirjam = await newPage();
    await server.quiesce(); // the notice is mailed before her link
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/notifications');
    await expect(
      mirjam.getByTestId('notifications.entry').filter({
        hasText: `${NORA.firstName} ist ab Di 17.11.2026 für den Mittagstisch angemeldet: Dienstag, Donnerstag. Ermässigung: 12 %.`,
      }),
    ).toHaveCount(1);
    await expect(mirjam.getByTestId('notifications.list')).not.toContainText('Familienrabatt');
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.child').filter({ hasText: NORA.firstName }).click();
    await expect(mirjam.getByTestId('meals.bill.total')).toHaveText('CHF 33.45');
    await expect(mirjam.getByTestId('meals.subscription')).not.toContainText('Familienrabatt');
    await shot('UJ-03.S13', 'MealSubscription', mirjam);
  });

  test('120 % and a reduction without a reason are refused @UJ-03.E14', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await lunchSites(karin, server);
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    const studentId = await childId(mirjam, server, NORA.firstName);

    await useSession(page, 'thomas');
    await page.goto('/meals');
    await page.getByTestId('meals.list.add').click();
    await page.getByTestId('meals.add.student').selectOption({ label: `${NORA.name} · ${NORA.class}` });
    await page.getByTestId('meals.form.day-1').check();
    await page.getByTestId('meals.form.discount').fill('120');
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.form')).toContainText('Prozentsatz zwischen 0 und 100.');
    await page.getByTestId('meals.form.discount').fill('12');
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.form')).toContainText('Bitte eine Begründung angeben.');
    await expect(page.getByTestId('meals.form')).not.toContainText('Prozentsatz zwischen 0 und 100.');
    await shot('UJ-03.E14', 'MealSubscription');

    // The server refuses the same, and a reduction by a guardian; nothing is stored.
    const subscribe = (who: typeof page, discountHundredths: number, discountReason: string) =>
      codeOf(
        mealCall(who, server, 'subscribeMeals', {
          idempotencyKey: key(),
          studentId,
          plan: {
            weekdays: [1],
            menu: MealMenu.MEAL_MENU_STANDARD,
            period: MealPeriod.MEAL_PERIOD_MONTH,
            firstDay: day(2026, 11, 9),
            discountHundredths,
            discountReason,
          },
        }),
      );
    expect(await subscribe(page, 12_000, REASON)).toBe(GrpcStatus.INVALID_ARGUMENT);
    expect(await subscribe(page, 1200, '')).toBe(GrpcStatus.INVALID_ARGUMENT);
    expect(await subscribe(mirjam, 1200, REASON)).toBe(GrpcStatus.PERMISSION_DENIED);
    expect((await mealCall(page, server, 'listMealSubscriptions', {})).rows).toHaveLength(0);
  });

  test('a guardian ends with a month, finance on any day @UJ-03.S15 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await lunchSites(karin, server);
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await subscribeLeo(page, server, MealPeriod.MEAL_PERIOD_MONTH);
    await at(server, '2026-11-18T10:00');
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    // Nora was signed in for December by mistake: her subscription has not begun, so it goes without a trace.
    await mealCall(page, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId: await childId(page, server, NORA.firstName),
      plan: {
        weekdays: [2],
        menu: MealMenu.MEAL_MENU_STANDARD,
        period: MealPeriod.MEAL_PERIOD_MONTH,
        firstDay: day(2026, 12, 1),
      },
    });
    await page.goto('/meals');
    await page.getByTestId('meals.child').filter({ hasText: NORA.firstName }).click();
    await expect(page.getByTestId('meals.bill.line')).toHaveCount(1);
    await page.getByTestId('meals.withdraw').click();
    await expect(page.getByTestId('meals.withdraw.form')).toContainText(
      'Das Abo ab 01.12.2026 hat noch nicht begonnen.',
    );
    await page.getByTestId('meals.withdraw.yes').click();
    await expect(page.getByTestId('meals.none')).toBeVisible();
    await page.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(page.getByTestId('meals.withdraw')).toHaveCount(0);
    await page.getByTestId('meals.end').click();
    await expect(page.getByTestId('meals.end.day').locator('option')).toHaveText(['30.11.2026', '31.12.2026']);
    await expect(page.getByTestId('meals.end.form')).toContainText(
      'Ein Abo endet mit einer Abrechnungsperiode. Muss es früher aufhören, bitte im Sekretariat melden.',
    );
    await shot('UJ-03.S15', 'MealSubscription');
    await page.getByTestId('meals.end.cancel').click();
    await expect(page.getByTestId('meals.end.form')).toHaveCount(0);

    // Thomas ends it on Thursday the 19th.
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    await thomas.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    await thomas.getByTestId('meals.end').click();
    await thomas.getByTestId('meals.end.day').fill('19.11.2026');
    await expect(thomas.getByTestId('meals.end.form')).toContainText('Mirjam Keller wird informiert.');
    await shot('UJ-03.S15', 'MealSubscription', thomas);
    await thomas.getByTestId('meals.end.save').click();
    await expect(thomas.getByTestId('meals.end.note')).toHaveText('Das Abo endet am 19.11.2026.');

    // Live for Mirjam: the credit for the two meals that fall away, and no meal after the 19th.
    await expectLines(page, [NOVEMBER, 'Abo endet am 19.11.2026 | 6 von 8 Mahlzeiten · 2 × −CHF 9.50 | −CHF 19.00']);
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 57.00');
    await expect(mealDay(page, '19.11.2026')).toBeVisible();
    await expect(mealDay(page, '24.11.2026')).toHaveCount(0);
    // Another menu for the last day changes neither the end nor the bill.
    await page.getByTestId('meals.edit').click();
    await page.getByTestId('meals.form.first').fill('19.11.2026');
    await page.getByTestId('meals.form.menu-3').click();
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.planned')).toContainText('ab 19.11.2026 bis 19.11.2026');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 57.00');
    await expect(page.getByTestId('meals.goOn')).toHaveCount(0);
    await expect(thomas.getByTestId('meals.planned').getByTestId('meals.goOn')).toHaveText('Ende aufheben');
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry').first()).toContainText(
      `Mittagstisch von ${LEO.firstName}: Das Abo endet am Do 19.11.2026.`,
    );
    await karin.goto('/audit');
    await expect(karin.getByTestId('audit.change').filter({ hasText: 'Mittagstisch endet am 19.11.2026' })).toHaveCount(
      1,
    );

    // The kitchen has Leo on Thursday and no longer from Tuesday on.
    const elena = await newPage();
    await useSession(elena, 'elena');
    await elena.getByTestId('kitchen.after').click();
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Donnerstag, 19.11.2026');
    await expectGuests(elena, [LEO.name]);
    await shot('UJ-03.S15', 'Kitchen', elena);
    for (const date of [
      'Freitag, 20.11.2026',
      'Samstag, 21.11.2026',
      'Sonntag, 22.11.2026',
      'Montag, 23.11.2026',
      'Dienstag, 24.11.2026',
    ]) {
      await elena.getByTestId('kitchen.after').click();
      await expect(elena.getByTestId('kitchen.day')).toHaveText(date);
    }
    await expect(elena.getByTestId('kitchen.total')).toHaveText('0');

    // The office takes the end back: Leo eats on, and November is billed as before.
    await thomas.getByTestId('meals.planned').getByTestId('meals.goOn').click();
    await expect(thomas.getByTestId('meals.end.note')).toHaveText('Das Abo endet nicht mehr am 19.11.2026.');
    await page.goto('/meals');
    await page.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 76.00');
    await expect(mealDay(page, '24.11.2026')).toBeVisible();
  });
});
