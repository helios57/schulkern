import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { MealMenu } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { StaffMealServiceDefinition } from '../../../frontend/src/gen/schulkern/meals/v1/staff';
import { expect, test } from '../../fixtures';
import { call, personId } from '../../fixtures/comm';
import { signInByLink, useSession } from '../../fixtures/login';
import { LEO, SITES, at, day, key, lunchSites } from '../../fixtures/meals';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.S9, S40 and E17 (slice 3A.4): a teacher's own meal and a guest's, billed to him and to the school, and cancelled before and after
// the cutoff. Boards StaffMeals and Kitchen.

const LUKAS = seed.people.lukas.name;
const GUEST = `Gast von ${LUKAS}`;

test.describe('UJ-03 staff and guest meals', () => {
  test('Lukas eats at Lernwil with a guest @UJ-03.S9 @phone', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-11-13T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await lunchSites(karin, server);
    await useSession(page, 'lukas');
    await page.getByTestId('shell.nav.meals').click();
    await expect(page.getByTestId('staff.none')).toHaveText('Du hast kein Essen angemeldet.');
    await page.getByTestId('staff.date').fill('17.11.2026');
    await page.getByTestId('staff.site').selectOption({ label: SITES.lernwil });
    await page.getByTestId('staff.own.menu-2').click();
    // The switch draws its own knob over the checkbox: the label is what a person clicks.
    await page.locator('label', { has: page.getByTestId('staff.guest') }).click();
    await expect(page.getByTestId('staff.guest.name')).toHaveValue(GUEST);
    await page.getByTestId('staff.guest.menu-2').click();
    await expect(page.getByTestId('staff.form')).toContainText('CHF 4.75, auf deine Rechnung.');
    await expect(page.getByTestId('staff.form')).toContainText('Bezahlt die Schule.');
    await page.getByTestId('staff.book').click();
    await expect(page.getByTestId('staff.meal')).toHaveText([
      /Mein Essen\s*Di 17\.11\.2026 · Lernwil · Vegetarisch · CHF 4\.75/,
      /Gast von Lukas Meier\s*Di 17\.11\.2026 · Lernwil · Vegetarisch · bezahlt die Schule/,
    ]);
    await shot('UJ-03.S9', 'StaffMeals');

    // The kitchen counts two more vegetarian meals: name, menu and Personal or Gast, nothing else.
    await at(server, '2026-11-17T07:00');
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.total-2')).toHaveText('2');
    await expect(elena.getByTestId('kitchen.guest')).toHaveText([
      new RegExp(`^\\s*${LUKAS}\\s*Personal\\s*$`),
      new RegExp(`^\\s*${GUEST}\\s*Gast\\s*$`),
    ]);
    await shot('UJ-03.S9', 'Kitchen', elena);

    // Lukas becomes Leo's father too: a notice about Leo opens his lunch, and the switch of the view opens the page of the new one.
    const lukas = seed.people.lukas;
    await call(karin, server, MasterDataServiceDefinition, 'linkGuardian', {
      idempotencyKey: key(),
      studentId: await personId(karin, server, PersonKind.PERSON_KIND_STUDENT, LEO.name),
      firstName: lukas.firstName,
      lastName: lukas.lastName,
      email: lukas.email,
      flags: { custody: true, academicView: true },
    });
    await page.goto('/meals/children');
    await expect(page).toHaveURL('/meals');
    await expect(page.locator('main')).toContainText(LEO.firstName);
    await expect(page.getByTestId('staff.form')).toHaveCount(0);
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId(`shell.account.role-${Role.ROLE_TEACHER}`).click();
    await expect(page.getByTestId('staff.meal')).toHaveCount(2);
    await expect(page).toHaveURL('/meals');

    // Thomas's overview: Lukas pays his at the staff price, the guest's is on the cost centre and billed to no one.
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    await thomas.getByTestId('meals.tab.second').click();
    const rows = thomas.getByTestId('staff.overview.row');
    await expect(rows).toHaveCount(2);
    for (const text of ['Di 17.11.2026', LUKAS, 'Personal', 'Vegetarisch', SITES.lernwil, 'CHF 4.75'])
      await expect(rows.nth(0)).toContainText(text);
    for (const text of [GUEST, 'Schule, Kostenstelle Verpflegung', 'CHF 9.50'])
      await expect(rows.nth(1)).toContainText(text);
    await shot('UJ-03.S9', 'StaffMeals', thomas);
    await thomas.getByTestId('staff.overview.site').selectOption({ label: SITES.lernwil });
    await expect(rows).toHaveCount(2);
    await thomas.getByTestId('staff.overview.site').selectOption({ label: SITES.spielhausen });
    await expect(thomas.getByTestId('staff.overview.empty')).toHaveText(
      'Kein Personal- oder Gästeessen am Standort Spielhausen.',
    );

    // A guardian books no staff meal.
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    const rpc = await rawRpc(mirjam.request, server.url);
    const m = StaffMealServiceDefinition.methods.bookStaffMeals;
    const request = m.requestType.fromPartial({
      idempotencyKey: key(),
      day: day(2026, 11, 20),
      ownMenu: MealMenu.MEAL_MENU_VEGAN,
    });
    expect(await codeOf(firstValueFrom(rpc.transport.request(StaffMealServiceDefinition, m, request)))).toBe(
      GrpcStatus.PERMISSION_DENIED,
    );
    rpc.close();
  });

  test('the secretary and the kitchen sign themselves up @UJ-03.S40', async ({ page, server, newPage, shot }) => {
    await at(server, '2026-11-13T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    await lunchSites(karin, server);
    const signUp = async (who: Page) => {
      await who.getByTestId('staff.date').fill('19.11.2026');
      await who.getByTestId('staff.site').selectOption({ label: SITES.spielhausen });
      await who.getByTestId('staff.own.menu-1').click();
      await who.getByTestId('staff.book').click();
      await expect(who.getByTestId('staff.meal')).toHaveText(
        /Mein Essen\s*Do 19\.11\.2026 · Spielhausen · Standard · CHF 4\.75/,
      );
    };
    await useSession(page, 'andrea');
    await page.getByTestId('shell.nav.meals').click();
    await page.getByTestId('meals.tab.second').click();
    await signUp(page);

    // The kitchen's menu has no Mittagstisch: Elena, signed in personally, finds her meal in the account menu, without an overview.
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.day')).toBeVisible();
    await expect(elena.getByTestId('shell.nav.meals')).toHaveCount(0);
    await elena.getByTestId('shell.account.open').click();
    await elena.getByTestId('shell.account.meal').click();
    await signUp(elena);
    await expect(elena.getByTestId('staff.overview.row')).toHaveCount(0);
    await shot('UJ-03.S40', 'StaffMeals', elena);

    const names = [seed.people.andrea.name, seed.people.elena.name];
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals/staff');
    const rows = thomas.getByTestId('staff.overview.row');
    await expect(rows).toHaveCount(2);
    for (const name of names) {
      const row = rows.filter({ hasText: name });
      for (const text of ['Do 19.11.2026', 'Personal', 'Standard', SITES.spielhausen, 'CHF 4.75'])
        await expect(row).toContainText(text);
    }
    await at(server, '2026-11-19T07:00');
    await elena.goto('/kitchen');
    await expect(elena.getByTestId('kitchen.total-1')).toHaveText('2');
    for (const name of names)
      await expect(elena.getByTestId('kitchen.guest').filter({ hasText: name })).toContainText('Personal');
    await shot('UJ-03.S40', 'Kitchen', elena);
  });

  test('cancelled the day before and after the cutoff @UJ-03.E17', async ({ page, server, newPage, shot }) => {
    await at(server, '2026-11-13T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    const sites = await lunchSites(karin, server);
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    const m = StaffMealServiceDefinition.methods.bookStaffMeals;
    const both = m.requestType.fromPartial({
      idempotencyKey: key(),
      day: day(2026, 11, 17),
      siteId: sites[SITES.lernwil]!,
      ownMenu: MealMenu.MEAL_MENU_VEGETARIAN,
      guestMenu: MealMenu.MEAL_MENU_VEGETARIAN,
      guest: GUEST,
    });
    await firstValueFrom(rpc.transport.request(StaffMealServiceDefinition, m, both));
    rpc.close();
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals/staff');
    const rows = thomas.getByTestId('staff.overview.row');
    await expect(rows).toHaveCount(2);

    // The day before: his meal and its line are gone.
    await at(server, '2026-11-16T15:00');
    await page.goto('/meals');
    await page.getByTestId('staff.meal').filter({ hasText: 'Mein Essen' }).getByTestId('staff.cancel').click();
    await expect(page.getByTestId('staff.meal')).toHaveCount(1);
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText(GUEST);

    // On the day at 08:30: the guest leaves the count live, the line on the cost centre stays.
    await at(server, '2026-11-17T08:30');
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.total')).toHaveText('1');
    await page.reload();
    await page.getByTestId('staff.meal').getByTestId('staff.cancel').click();
    await expect(page.getByTestId('staff.none')).toHaveText('Du hast kein Essen angemeldet.');
    await expect(elena.getByTestId('kitchen.total')).toHaveText('0');
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText('CHF 9.50');
    await expect(rows).toContainText('spät abgemeldet');
    await shot('UJ-03.E17', 'StaffMeals');
    await shot('UJ-03.E17', 'Kitchen', elena);
  });
});
