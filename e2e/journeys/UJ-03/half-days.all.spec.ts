import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { HALF, fillChange, flip } from '../../fixtures/half-days';
import { signIn, useSession } from '../../fixtures/login';
import { LEO, childId, day, key, mealCall } from '../../fixtures/meals';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';

// UJ-03.E19: the half-days and the lunch together (both features on, project `all`; boards Schedule, ScheduleDecision, Notifications;
// REQ-CUST-ACAD-005, REQ-CUST-OPS-003). Leo attends Tuesday and Thursday the whole day and eats on both. The day is 2026-10-06.

const HIT =
  'An diesen Tagen fällt ein Halbtag oder der Mittag weg, und das Mittagessen ist angemeldet: Donnerstag. Das Abo ändert sich nicht von selbst.';

test.describe('UJ-03 the lunch and the half-days', () => {
  test('dropping Thursday afternoon names the lunch, and the family and the office decide about it @UJ-03.E19', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await signIn(page, server, mail, seed.people.mirjam.email);
    const studentId = await childId(page, server, LEO.firstName);
    await mealCall(page, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId,
      plan: {
        weekdays: [2, 4],
        menu: MealMenu.MEAL_MENU_VEGETARIAN,
        period: MealPeriod.MEAL_PERIOD_UNTIL_CHRISTMAS,
        firstDay: day(2026, 10, 8),
      },
    });
    await page.goto('/');
    await page.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await page.getByTestId('week.halfDays').click();
    await fillChange(page, {
      flip: [HALF.friMorning],
      from: '2026-10-26',
      reason: 'Leo hat am Donnerstag Musikschule.',
    });
    const line = page.locator('[data-e2e="schedule.preview.line"][data-kind="meals"]');
    await expect(line).toContainText('Mittagstisch');
    await expect(line).toContainText('Das Abo bleibt, wie es ist: Dienstag, Donnerstag.');
    await flip(page, HALF.thuAfternoon);
    await expect(line).toContainText(HIT);
    await shot('UJ-03.E19', 'Schedule');
    await page.getByTestId('schedule.form.send').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Wartet auf Entscheid');

    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/half-days/requests');
    await expect(karin.getByTestId('decide.effect').filter({ hasText: HIT })).toHaveCount(1);
    await shot('UJ-03.E19', 'ScheduleDecision', karin);
    await karin.getByTestId('decide.approve').click();
    await expect(page.getByTestId('schedule.request.state')).toHaveText('Bewilligt');

    // The family and the office decide; the subscription is as it was.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    for (const who of [page, andrea]) {
      await who.goto('/notifications');
      await expect(who.getByTestId('notifications.entry').filter({ hasText: 'Mittagessen' })).toContainText(
        'Die Halbtage von Leo ändern ab Mo 26.10.2026. An diesen Tagen fällt ein Halbtag oder der Mittag weg, und das Mittagessen ist angemeldet: Donnerstag.',
      );
    }
    await shot('UJ-03.E19', 'Notifications', andrea);
    await page.goto('/meals');
    await page.getByTestId('meals.child').filter({ hasText: LEO.firstName }).click();
    await expect(page.getByTestId('meals.subscription')).toContainText('Dienstag, Donnerstag · 2 Mahlzeiten pro Woche');
    await expect(page.getByTestId('meals.planned')).toHaveCount(0);
  });
});
