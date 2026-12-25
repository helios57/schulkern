import type { Page } from '@playwright/test';
import { MealMenu } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { fillLeo } from '../../fixtures/health';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { adultEats, childrenEat, lunchEveryDay } from '../../fixtures/lunch-list';
import { SITES, childId, day, key, mealCall } from '../../fixtures/meals';
import { announceVisit } from '../../fixtures/missing';
import { seed } from '../../fixtures/seed';

// UJ-03.S89 (slice 7B.7; REQ-CUST-OPS-021): the lunch of a day as it really is, live, with the number of the kitchen. It needs the features meals
// and absences. Boards LunchList and Kitchen.

const TUESDAY = day(2027, 1, 12);

test('Karin and Elena see the same portions go down live, and who brings her own food @UJ-03.S89 @phone', async ({
  page: elena,
  server,
  mail,
  newPage,
  shot,
}) => {
  await server.clock.set('2027-01-11T10:00:00+01:00');
  const [karin, lukas, claudia, family] = [await newPage(), await newPage(), await newPage(), await newPage()];
  await useSession(karin, 'karin');
  const sites = await lunchEveryDay(karin, server);
  await childrenEat(karin, server, [
    { name: 'Emma Vogel', weekdays: [2], menu: MealMenu.MEAL_MENU_VEGETARIAN },
    { name: 'Ben Kaufmann', weekdays: [2] },
    { name: 'Jonas Flury', weekdays: [2] },
    { name: 'Mia Roth', weekdays: [2] },
  ]);
  await adultEats(karin, server, seed.people.lukas.name, [2], sites[SITES.lernwil]!);
  await announceVisit(karin, server, { firstName: 'Sara', lastName: 'Wenger', eats: true });
  await server.clock.set('2027-01-12T07:00:00+01:00');
  await server.quiesce();

  for (const [page, who] of [
    [elena, 'elena'],
    [karin, 'karin'],
    [lukas, 'lukas'],
  ] as const) {
    await useSession(page, who);
    await page.goto('/lunch');
    await page.getByTestId('lunch.view.day').click();
    await expect(page.getByTestId('lunch.day')).toHaveCount(1);
    // A teacher's lists open with his own site and level.
    if (who === 'lukas') {
      await page.getByTestId('lists.filter.site').selectOption({ label: 'Alle Standorte' });
      await page.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
    }
    await expect(page.getByTestId('lunch.day').getByRole('heading', { level: 2 })).toHaveText('Dienstag, 12.01.2027');
    await expect(page.getByTestId('lunch.total')).toHaveText('6 Portionen');
  }
  const kitchen = await newPage();
  await useSession(kitchen, 'elena');
  await kitchen.goto('/kitchen');
  await expect(kitchen.getByTestId('kitchen.guest')).toHaveCount(6);
  await expect(kitchen.getByTestId('kitchen.guest').filter({ hasText: 'Sara Wenger' })).toContainText('Besuch');
  const visit = elena.getByTestId('lunch.group').filter({ hasText: 'Besuch (1)' });
  await expect(visit.getByTestId('lunch.person')).toContainText(['Sara W.']);

  // Only the kitchen and the care staff read what somebody eats and must not eat.
  const row = (name: string) => elena.getByTestId('lunch.person').filter({ hasText: name });
  await expect(row('Emma V.').getByTestId('lunch.menu')).toHaveText('Vegetarisch');
  await expect(row('Ben K.').getByTestId('lunch.tag')).toHaveText('Milch');
  for (const page of [karin, lukas]) {
    await expect(page.getByTestId('lunch.person').filter({ hasText: 'Ben K.' })).toHaveCount(1);
    await expect(page.getByTestId('lunch.menu').or(page.getByTestId('lunch.tag'))).toHaveCount(0);
  }

  // Jonas is ill, Mia only does not eat: two portions less, live, on every page; she is there with her own food, he nowhere.
  await signInByLink(family, server, mail, 'cornelia.flury@example.ch');
  await reportAbsent(family, server, { firstName: 'Jonas', first: TUESDAY });
  await signInByLink(family, server, mail, 'sonja.roth@example.ch');
  const mia = await childId(family, server, 'Mia');
  await mealCall(family, server, 'cancelMeal', { idempotencyKey: key(), studentId: mia, day: TUESDAY });
  for (const page of [elena, karin, lukas]) {
    await expect(page.getByTestId('lunch.total')).toHaveText('4 Portionen');
    await expect(page.getByTestId('lunch.own')).toContainText('Mia R.');
    await expect(page.getByTestId('lunch.days')).not.toContainText('Jonas F.');
  }
  await expect(kitchen.getByTestId('kitchen.guest')).toHaveCount(4);
  await shot('UJ-03.S89', 'Kitchen', kitchen);
  await shot('UJ-03.S89', 'LunchList');

  // Who sits at the table without a lunch changes live too, on every page: Julia is ill, and Leo's family enters his allergies.
  await signIn(claudia, server, mail, seed.people.claudia.email);
  await claudia.goto('/lunch');
  await claudia.getByTestId('lunch.view.day').click();
  await expect(claudia.getByTestId('lunch.day')).toHaveCount(1);
  if ((await claudia.getByTestId('lists.filter.site').inputValue()) !== '')
    await claudia.getByTestId('lists.filter.site').selectOption({ label: 'Alle Standorte' });
  const own = (page: Page, name: string) => page.getByTestId('lunch.own.person').filter({ hasText: name });
  for (const page of [elena, claudia]) {
    await expect(own(page, 'Julia W.')).toHaveCount(1);
    await expect(own(page, 'Leo K.').getByTestId('lunch.tag')).toHaveCount(0);
  }
  await signInByLink(family, server, mail, 'katrin.widmer@example.ch');
  await reportAbsent(family, server, { firstName: 'Julia', first: TUESDAY });
  await signInByLink(family, server, mail, seed.people.mirjam.email);
  await fillLeo(family, server, await childId(family, server, 'Leo'), [7]);
  for (const page of [elena, claudia]) {
    await expect(own(page, 'Julia W.')).toHaveCount(0);
    await expect(own(page, 'Leo K.').getByTestId('lunch.tag')).toHaveText(['Erdnüsse', 'Milch']);
  }
  await expect(own(karin, 'Leo K.').getByTestId('lunch.tag')).toHaveCount(0);

  // The file is of the week with everybody, and the page says so while the day is searched.
  await expect(karin.getByTestId('lunch.pdf.all')).toHaveCount(0);
  await karin.getByTestId('search').fill('emma');
  await expect(karin.getByTestId('lunch.total')).toHaveText('1 von 4 Portionen');
  await expect(karin.getByTestId('lunch.pdf.all')).toContainText('Das PDF enthält die ganze Woche mit allen');
  await karin.getByTestId('search').fill('');

  // The week stays as it is registered.
  await karin.getByTestId('lunch.view.week').click();
  await expect(karin.getByTestId('lunch.day')).toHaveCount(5);
  await expect(karin.getByTestId('lunch.day').nth(1).getByTestId('lunch.total')).toHaveText('5 Portionen');

  // Another day, and one without lunch.
  await elena.getByTestId('lunch.date').fill('19.01.2027');
  await expect(elena.getByTestId('lunch.day').getByRole('heading', { level: 2 })).toHaveText('Dienstag, 19.01.2027');
  await expect(elena.getByTestId('lunch.total')).toHaveText('5 Portionen');
  await elena.getByTestId('lunch.date').fill('16.01.2027');
  await expect(elena.getByTestId('lunch.none')).toHaveText('An diesem Tag ist niemand angemeldet.');
});
