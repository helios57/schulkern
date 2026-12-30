import { MealMenu } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  LEO,
  NORA,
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

// UJ-03.S15 (slice 3A.3): the end of a subscription, and one that is taken back before it begins. Boards MealSubscription and Kitchen.

const NOVEMBER = 'Pauschale November 2026 | 2 Wochentage | CHF 75.00';

test.describe('UJ-03 the end of a subscription', () => {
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
    await subscribeLeo(page, server);
    await at(server, '2026-11-18T10:00');
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    // Nora was signed in for December by mistake: her subscription has not begun, so it goes without a trace.
    await mealCall(page, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId: await childId(page, server, NORA.firstName),
      plan: {
        weekdays: [2],
        menu: MealMenu.MEAL_MENU_STANDARD,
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
      'Ein Abo endet am Ende eines Monats. Muss es früher aufhören, bitte im Sekretariat melden.',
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

    // Live for Mirjam: no meal after the 19th, and November costs what it cost.
    await expect(mealDay(page, '24.11.2026')).toHaveCount(0);
    await expectLines(page, [NOVEMBER]);
    await expect(mealDay(page, '19.11.2026')).toBeVisible();
    // Another menu for the last day changes neither the end nor the bill.
    await page.getByTestId('meals.edit').click();
    await page.getByTestId('meals.form.first').fill('19.11.2026');
    await page.getByTestId('meals.form.menu-3').click();
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.planned')).toContainText('ab 19.11.2026 bis 19.11.2026');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');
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

    // The office takes the end back: Leo eats on.
    await thomas.getByTestId('meals.planned').getByTestId('meals.goOn').click();
    await expect(thomas.getByTestId('meals.end.note')).toHaveText('Das Abo endet nicht mehr am 19.11.2026.');
    await page.goto('/meals');
    await page.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');
    await expect(mealDay(page, '24.11.2026')).toBeVisible();
  });
});
