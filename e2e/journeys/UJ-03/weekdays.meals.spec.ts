import { expect, test } from '../../fixtures';
import { setUpSites } from '../../fixtures/grids';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  LEO,
  NORA,
  SITES,
  at,
  expectGuests,
  expectLines,
  lunchSites,
  mealCall,
  mealDay,
  moveClass,
  subscribeLeo,
} from '../../fixtures/meals';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-03.S12, E12 and S16 (slice 3A.2): the meal weekdays of each site, the month as one line, and single meals. Boards
// SettingsSchool, MealSubscription and Kitchen.

const NOVEMBER = 'Pauschale November 2026 | 2 Wochentage | CHF 75.00';
const ONLY = 'Am Standort Spielhausen gibt es Mittagessen nur montags, dienstags und donnerstags.';

test.describe('UJ-03 meal weekdays per site', () => {
  test('the sites serve their weekdays, and the month is one line @UJ-03.S12 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    const rpc = await rawRpc(karin.request, server.url);
    await setUpSites(rpc);
    rpc.close();

    // Karin sets the weekdays of both sites and reads the amounts.
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.meals');
    for (const text of ['CHF 40.00, CHF 75.00, CHF 105.00', '08:00', 'Verpflegung'])
      await expect(card).toContainText(text);
    await card.getByTestId('settings.meals.edit').click();
    await expect(card.getByTestId('settings.meals.rate-0')).toHaveValue('9.50');
    await expect(card.getByTestId('settings.meals.staffRate-0')).toHaveValue('4.75');
    const spielhausen = card.getByTestId(`settings.meals.site-${SITES.spielhausen}`);
    await spielhausen.getByTestId('settings.meals.day-3').uncheck();
    await spielhausen.getByTestId('settings.meals.day-5').uncheck();
    const lernwil = card.getByTestId(`settings.meals.site-${SITES.lernwil}`);
    await lernwil.getByTestId('settings.meals.day-3').uncheck();
    await lernwil.getByTestId('settings.meals.day-4').uncheck();
    await shot('UJ-03.S12', 'SettingsSchool', karin);
    await card.getByTestId('settings.meals.save').click();
    await expect(card.getByTestId('settings.meals.saved')).toHaveText('Gespeichert um 10:00');
    await expect(card).toContainText('Montag, Dienstag, Donnerstag');
    await expect(card).toContainText('Montag, Dienstag, Freitag');

    // Mirjam subscribes Leo: the form says what it costs before she saves.
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await page.goto('/meals');
    await page.getByTestId('meals.subscribe').click();
    await page.getByTestId('meals.form.day-2').check();
    await page.getByTestId('meals.form.day-4').check();
    await page.getByTestId('meals.form.menu-2').click();
    await page.getByTestId('meals.form.first').fill('03.11.2026');
    await expect(page.getByTestId('meals.form.cost')).toHaveText(
      '2 Mahlzeiten pro Woche · Pauschale CHF 75.00 pro Monat ab November 2026',
    );
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.subscription')).toContainText(SITES.spielhausen);
    await expect(page.getByTestId('meals.subscription')).toContainText('2 Mahlzeiten pro Woche');
    await expectLines(page, [NOVEMBER]);
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');
    await shot('UJ-03.S12', 'MealSubscription');

    // Finance's list has the site and the meals per week.
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    const row = thomas.getByTestId('meals.list.row');
    await expect(row).toContainText(`${SITES.spielhausen} · Di, Do · 2 Mahlzeiten pro Woche`);
    await thomas.getByTestId('meals.list.site').selectOption({ label: SITES.lernwil });
    await expect(thomas.getByTestId('meals.list.empty')).toHaveText('Kein Abo gefunden.');

    // The kitchen of Spielhausen has Leo on Tuesday, the one of Lernwil has not, and on Wednesday nobody cooks.
    const elena = await newPage();
    await useSession(elena, 'elena');
    await elena.getByTestId('kitchen.after').click();
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Dienstag, 03.11.2026');
    const site = (name: string) => elena.getByTestId('kitchen.site').filter({ hasText: name });
    await site(SITES.spielhausen).click();
    await expectGuests(elena, [LEO.name]);
    await site(SITES.lernwil).click();
    await expect(elena.getByTestId('kitchen.nobody')).toBeVisible();
    await elena.getByTestId('kitchen.after').click();
    await expect(elena.getByTestId('kitchen.day')).toHaveText('Mittwoch, 04.11.2026');
    await site('Alle').click();
    await expect(elena.getByTestId('kitchen.closed')).toHaveText('An diesem Tag wird nicht gekocht.');
    await shot('UJ-03.S12', 'Kitchen', elena);
  });

  test('a weekday the site does not serve is refused with the way to the office @UJ-03.E12', async ({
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
    await page.goto('/meals');

    // A single meal on Wednesday, then Wednesday as a weekday of the subscription.
    await page.getByTestId('meals.extra.date').fill('11.11.2026');
    await page.getByTestId('meals.extra.add').click();
    await expect(page.getByTestId('meals.notServed')).toContainText(ONLY);
    await expect(page.getByTestId('meals.office')).toHaveAttribute('href', `mailto:${seed.people.andrea.email}`);
    await expect(page.getByTestId('meals.office')).toHaveText('Sekretariat anschreiben');
    await page.getByTestId('meals.edit').click();
    for (const weekday of [3, 5])
      await expect(page.locator('label', { has: page.getByTestId(`meals.form.day-${weekday}`) })).toContainText(
        'kein Mittagessen',
      );
    await page.getByTestId('meals.form.day-3').check();
    await expect(page.getByTestId('meals.notServed')).toContainText(ONLY);
    await page.getByTestId('meals.form.save').click();
    await expect(page.getByTestId('meals.notServed')).toContainText(ONLY);
    await shot('UJ-03.E12', 'MealSubscription');
    await page.getByTestId('meals.form.cancel').click();
    await expectLines(page, [NOVEMBER]);

    // Karin adds Wednesday: the subscription stays as it is, and Wednesday can be chosen now.
    await karin.goto('/settings');
    const card = karin.getByTestId('settings.meals');
    await card.getByTestId('settings.meals.edit').click();
    await card.getByTestId(`settings.meals.site-${SITES.spielhausen}`).getByTestId('settings.meals.day-3').check();
    await expect(card).toContainText('Bestehende Abos bleiben, wie sie sind.');
    await card.getByTestId('settings.meals.save').click();
    await expect(card).toContainText('Montag, Dienstag, Mittwoch, Donnerstag');
    await shot('UJ-03.E12', 'SettingsSchool', karin);
    await server.quiesce();
    await page.reload();
    await expect(page.getByTestId('meals.subscription')).toContainText('Dienstag, Donnerstag · 2 Mahlzeiten pro Woche');
    await expectLines(page, [NOVEMBER]);
    await page.getByTestId('meals.extra.date').fill('11.11.2026');
    await page.getByTestId('meals.extra.add').click();
    await expect(page.getByTestId('meals.note')).toHaveText('Mi 11.11.2026 ist angemeldet.');

    // Leo's class moves to Lernwil, which serves no lunch on Thursdays: he eats there from the next open day on, and the office knows.
    const lernwil = (await mealCall(karin, server, 'getMealSettings', {})).settings!.sites.find(
      (x) => x.name === SITES.lernwil,
    )!;
    await moveClass(karin, server, LEO.class, lernwil.siteId);
    await at(server, '2026-11-05T07:00');
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/meals');
    await expect(andrea.getByTestId('meals.list.notServed')).toHaveText('Kein Mittagessen: Do');
    await andrea.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    await expect(andrea.getByTestId('meals.weekdaysNotServed')).toHaveText(
      'Am Standort Lernwil gibt es an diesen Tagen des Abos kein Mittagessen: Donnerstag. Bitte mit der Familie klären.',
    );
    await shot('UJ-03.E12', 'MealSubscription', andrea);
    await andrea.goto('/notifications');
    await expect(andrea.getByTestId('notifications.entry').first()).toContainText(
      `${LEO.firstName} isst ab Do 05.11.2026 am Standort Lernwil`,
    );
    const elena = await newPage();
    await at(server, '2026-11-10T07:00');
    await useSession(elena, 'elena');
    await elena.getByTestId('kitchen.site').filter({ hasText: SITES.lernwil }).click();
    await expectGuests(elena, [LEO.name]);
    await shot('UJ-03.E12', 'Kitchen', elena);
  });

  test('a single meal joins and leaves the count, a cancelled day is taken again @UJ-03.S16 @phone', async ({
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
    await at(server, '2026-11-06T10:00');
    const elena = await newPage();
    await useSession(elena, 'elena');
    const forward = async (days: number, title: string) => {
      for (let i = 0; i < days; i++) {
        const before = await elena.getByTestId('kitchen.day').textContent();
        await elena.getByTestId('kitchen.after').click();
        await expect(elena.getByTestId('kitchen.day')).not.toHaveText(before!);
      }
      await expect(elena.getByTestId('kitchen.day')).toHaveText(title);
    };
    await forward(3, 'Montag, 09.11.2026');
    await expect(elena.getByTestId('kitchen.total')).toHaveText('0');

    // Nora has no subscription: Monday the 9th as a single meal is live in the kitchen and one line on the bill.
    await page.goto('/meals');
    const child = (name: string) => page.getByTestId('meals.child').filter({ hasText: name }).click();
    await child(NORA.firstName);
    await expect(page.getByTestId('meals.extra.help')).toContainText('Eine einzelne Mahlzeit kostet CHF 9.50.');
    await page.getByTestId('meals.extra.menu').selectOption({ label: 'Vegetarisch' });
    await page.getByTestId('meals.extra.date').fill('09.11.2026');
    await page.getByTestId('meals.extra.add').click();
    await expect(mealDay(page, '09.11.2026')).toContainText('einzelne Mahlzeit · Vegetarisch');
    await expectGuests(elena, [NORA.name]);
    await expectLines(page, ['Einzelne Mahlzeit | Mo 09.11.2026 | CHF 9.50']);
    await shot('UJ-03.S16', 'MealSubscription');
    await shot('UJ-03.S16', 'Kitchen', elena);

    // Leo's Tuesday the 17th off and on again: the count follows, the bill does not change.
    await child(LEO.firstName);
    await forward(8, 'Dienstag, 17.11.2026');
    await expect(elena.getByTestId('kitchen.total')).toHaveText('1');
    await mealDay(page, '17.11.2026').getByTestId('meals.day.cancel').click();
    await expect(elena.getByTestId('kitchen.total')).toHaveText('0');
    await mealDay(page, '17.11.2026').getByTestId('meals.day.signIn').click();
    await expect(elena.getByTestId('kitchen.total')).toHaveText('1');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 75.00');

    // On Monday at 07:30, before the cutoff, she takes the single meal back: it leaves the count and the bill.
    await at(server, '2026-11-09T07:30');
    await elena.reload();
    await expect(elena.getByTestId('kitchen.total')).toHaveText('1');
    await page.reload();
    await child(NORA.firstName);
    await mealDay(page, '09.11.2026').getByTestId('meals.day.cancel').click();
    await expect(mealDay(page, '09.11.2026')).toHaveCount(0);
    await expect(elena.getByTestId('kitchen.total')).toHaveText('0');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 0.00');
  });
});
