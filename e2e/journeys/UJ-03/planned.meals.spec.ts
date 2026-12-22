import { MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { LEO, at, expectLines, lunchSites, subscribeLeo } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';

// UJ-03.S17 and E18 (milestone 3A; REQ-CUST-OPS-003): the planned subscriptions one by one, and what a guardian changes in a running
// billing period. Leo eats on Tuesday and Thursday since 3 November 2026, per month. Board MealSubscription.

const NOVEMBER = 'Mittagstisch November 2026 | Dienstag, Donnerstag · 8 × CHF 9.50 | CHF 76.00';
const DECEMBER = 'Mittagstisch Dezember 2026 | Dienstag · 3 × CHF 9.50 | CHF 28.50';

test.describe('UJ-03 a planned change of the lunch', () => {
  test('the present and the planned subscription are changed and taken back one by one @UJ-03.S17 @phone', async ({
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
    await at(server, '2026-11-06T10:00');
    await page.goto('/meals');
    const present = page.getByTestId('meals.subscription');
    const planned = page.getByTestId('meals.planned');
    await expect(planned).toHaveCount(0);

    // From December on Tuesday alone.
    await present.getByTestId('meals.edit').click();
    await page.getByTestId('meals.form.first').fill('01.12.2026');
    await page.getByTestId('meals.form.day-4').uncheck();
    await page.getByTestId('meals.form.save').click();
    await expect(planned.getByRole('heading')).toHaveText('Geplant ab 01.12.2026');
    await expect(planned).toContainText('Dienstag · 1 Mahlzeit pro Woche');
    await expect(present).toContainText('ab 03.11.2026 bis 30.11.2026');

    // The present one goes vegan from the 17th: until the planned one begins, two Tuesdays and two Thursdays.
    await present.getByTestId('meals.edit').click();
    await page.getByTestId('meals.form.first').fill('17.11.2026');
    await page.getByTestId('meals.form.menu-3').click();
    await expect(page.getByTestId('meals.form.until')).toHaveText(
      'Gilt bis 30.11.2026. Danach beginnt das geplante Abo.',
    );
    await expect(page.getByTestId('meals.form.cost')).toContainText('4 × CHF 9.50 = CHF 38.00');
    await shot('UJ-03.S17', 'MealSubscription');
    await page.getByTestId('meals.form.save').click();
    await expect(planned.getByRole('heading')).toHaveText(['Geplant ab 17.11.2026', 'Geplant ab 01.12.2026']);
    await expect(planned.first()).toContainText('Vegan');

    // Taken back: Tuesday and Thursday as before, until the planned one begins.
    await planned.first().getByTestId('meals.withdraw').click();
    await expect(page.getByTestId('meals.withdraw.form')).toContainText(
      'Das Abo ab 17.11.2026 hat noch nicht begonnen.',
    );
    await expect(page.getByTestId('meals.withdraw.form')).toContainText('Das Abo davor läuft dann weiter.');
    await shot('UJ-03.S17', 'MealSubscription');
    await page.getByTestId('meals.withdraw.yes').click();
    await expect(page.getByTestId('meals.end.note')).toHaveText('Das Abo ab 17.11.2026 ist zurückgenommen.');
    await expect(planned.getByRole('heading')).toHaveText('Geplant ab 01.12.2026');
    await expect(present).toContainText('ab 03.11.2026 bis 30.11.2026');
    await expect(present).toContainText('Vegetarisch');
    // What is planned stands in the bill, the vegan days cost nothing more.
    await expectLines(page, [NOVEMBER, DECEMBER]);

    // Finance has the same list: Thomas changes the planned one, then takes it back, and the first goes on without an end.
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    await thomas.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    const hers = thomas.getByTestId('meals.planned');
    await hers.getByTestId('meals.edit').click();
    await expect(thomas.getByTestId('meals.form.first')).toHaveValue('01.12.2026');
    await thomas.getByTestId('meals.form.day-1').check();
    await thomas.getByTestId('meals.form.save').click();
    await expect(hers).toContainText('Montag, Dienstag · 2 Mahlzeiten pro Woche');
    await expect(planned).toContainText('Montag, Dienstag · 2 Mahlzeiten pro Woche');
    await hers.getByTestId('meals.withdraw').click();
    await shot('UJ-03.S17', 'MealSubscription', thomas);
    await thomas.getByTestId('meals.withdraw.yes').click();
    await expect(hers).toHaveCount(0);
    await expect(planned).toHaveCount(0);
    await expect(present).toContainText('ab 03.11.2026');
    await expect(present).not.toContainText('30.11.2026');
    await expectLines(page, [NOVEMBER]);
    await page.goto('/notifications');
    const entries = page.getByTestId('notifications.entry');
    await expect(entries.filter({ hasText: 'Montag, Dienstag' })).toHaveCount(1);
    await expect(entries.filter({ hasText: '01.12.2026' })).toHaveCount(2);
  });

  test('in a running month she swaps from a Monday, adds from any day, and the office does the rest @UJ-03.E18', async ({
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
    await server.quiesce();
    await at(server, '2026-11-10T10:00');
    await server.quiesce();
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await page.goto('/meals');
    const present = page.getByTestId('meals.subscription');
    const refused = page.getByTestId('meals.form.error');
    const REFUSED =
      'In der laufenden Rechnungsperiode geht diese Änderung nur über das Sekretariat. Ab dem 01.12.2026 geht sie hier.';

    await present.getByTestId('meals.edit').click();
    await expect(page.getByTestId('meals.form.rule')).toHaveText(
      'Tauschen geht ab einem Montag. Weniger Tage gibt es ab der nächsten Rechnungsperiode oder über das Sekretariat.',
    );
    await page.getByTestId('meals.form.day-4').uncheck();
    await page.getByTestId('meals.form.day-1').check();
    await page.getByTestId('meals.form.first').fill('12.11.2026');
    await page.getByTestId('meals.form.save').click();
    await expect(refused).toHaveText(REFUSED);
    await shot('UJ-03.E18', 'MealSubscription');
    await page.getByTestId('meals.form.first').fill('16.11.2026');
    await page.getByTestId('meals.form.save').click();
    const planned = page.getByTestId('meals.planned');
    await expect(planned).toContainText('Montag, Dienstag · 2 Mahlzeiten pro Woche');

    // One weekday fewer is the office's, one more is saved from a Wednesday on.
    await planned.getByTestId('meals.edit').click();
    await page.getByTestId('meals.form.day-2').uncheck();
    await page.getByTestId('meals.form.save').click();
    await expect(refused).toHaveText(REFUSED);
    await page.getByTestId('meals.form.day-2').check();
    await page.getByTestId('meals.form.day-4').check();
    await page.getByTestId('meals.form.first').fill('18.11.2026');
    await page.getByTestId('meals.form.save').click();
    await expect(planned.getByRole('heading')).toHaveText(['Geplant ab 16.11.2026', 'Geplant ab 18.11.2026']);
    await expect(planned.nth(1)).toContainText('Montag, Dienstag, Donnerstag · 3 Mahlzeiten pro Woche');
    // Tuesday and Thursday until the 12th, Monday and Tuesday from the 16th, Thursday again from the 19th.
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 104.50');
  });
});
