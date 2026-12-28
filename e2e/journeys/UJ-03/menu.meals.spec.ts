import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { MenuServiceDefinition } from '../../../frontend/src/gen/schulkern/meals/v1/menu';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { LEO, at, day, key, mealCall } from '../../fixtures/meals';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.S5 (slice 3A.4): the weekly menu with its allergens, a draft until it is published, and the red badge on the kitchen list for
// the one child whose consented, life-threatening tag matches her dish. Boards MenuPlan and Kitchen.

const BEN = seed.roster.students.find((s) => s.name === 'Ben Kaufmann')!;
const DISH = 'Gemüse-Erdnuss-Curry mit Reis';

test.describe('UJ-03 the weekly menu', () => {
  test('a draft, its allergens, the publication and a live correction @UJ-03.S5 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-11-13T10:00');
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    // Leo eats vegetarian and Ben the standard menu on Tuesdays.
    const plan = { weekdays: [2], period: MealPeriod.MEAL_PERIOD_UNTIL_CHRISTMAS, firstDay: day(2026, 11, 17) };
    const { students } = await mealCall(thomas, server, 'listMealStudents', {});
    for (const [child, menu] of [
      [LEO, MealMenu.MEAL_MENU_VEGETARIAN],
      [BEN, MealMenu.MEAL_MENU_STANDARD],
    ] as const)
      await mealCall(thomas, server, 'subscribeMeals', {
        idempotencyKey: key(),
        studentId: students.find((s) => `${s.firstName} ${s.lastName}` === child.name)!.studentId,
        plan: { ...plan, menu },
      });

    // Elena enters the week of the 16th and saves a draft; Mirjam does not see it.
    await useSession(page, 'elena');
    await page.getByTestId('shell.nav.menu').click();
    await expect(page.getByTestId('menu.week')).toHaveText('09.11.–13.11.2026');
    await page.getByTestId('menu.after').click();
    await expect(page.getByTestId('menu.week')).toHaveText('16.11.–20.11.2026');
    if (await page.getByTestId('menu.tab').first().isVisible()) await page.getByTestId('menu.tab').nth(1).click();
    const tuesday = page.getByTestId('menu.day-17.11.2026');
    await tuesday.getByTestId('menu.dish-1').fill('Pouletgeschnetzeltes mit Reis');
    await tuesday.getByTestId('menu.dish-2').fill(DISH);
    await expect(tuesday.getByText('Allergene nicht angegeben')).toHaveCount(2);
    await tuesday.getByTestId('menu.pick-2').click();
    for (let group = 1; group <= 14; group++) await expect(tuesday.getByTestId(`menu.allergen-${group}`)).toBeVisible();
    await expect(tuesday.getByRole('checkbox', { name: 'Sesamsamen' })).toBeVisible();
    await tuesday.getByTestId('menu.allergen-5').check();
    await tuesday.getByTestId('menu.allergen-9').check();
    await shot('UJ-03.S5', 'MenuPlan');
    await tuesday.getByTestId('menu.picked').click();
    await expect(tuesday.getByText('Allergene nicht angegeben')).toHaveCount(1);
    // Another week would drop what is typed: the page asks first.
    await page.getByTestId('menu.after').click();
    await expect(page.getByTestId('menu.unsaved')).toContainText(
      'Diese Woche hat Änderungen, die noch nicht gespeichert sind.',
    );
    await page.getByTestId('menu.unsaved.stay').click();
    await expect(tuesday.getByTestId('menu.dish-2')).toHaveValue(DISH);
    // Signing out asks too, and the account menu does not stand over the question.
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.signout').click();
    await expect(page.getByTestId('menu.unsaved')).toBeVisible();
    await expect(page.getByTestId('shell.account.signout')).toBeHidden();
    await page.getByTestId('menu.unsaved.stay').click();
    await expect(tuesday.getByTestId('menu.dish-2')).toHaveValue(DISH);
    await page.getByTestId('menu.save').click();
    await expect(page.getByTestId('menu.note')).toHaveText('Gespeichert.');
    await expect(page.getByTestId('menu.state')).toHaveText('Entwurf');
    await mirjam.goto('/meals');
    await mirjam.getByTestId('meals.tab.second').click();
    await mirjam.getByTestId('menu.after').click();
    await expect(mirjam.getByTestId('menu.unpublished')).toHaveText(
      'Der Menüplan für diese Woche ist noch nicht veröffentlicht.',
    );

    // Published: Mirjam reads every dish with its allergens, live, and what nobody declared says so.
    await page.getByTestId('menu.publish').click();
    await expect(page.getByTestId('menu.state')).toHaveText('Veröffentlicht');
    const plate = mirjam.getByTestId('menu.day-17.11.2026');
    await expect(plate.getByTestId('menu.dish-2')).toContainText(DISH);
    await expect(plate.getByTestId('menu.dish-2')).toContainText('Enthält: Erdnüsse, Sellerie');
    await expect(plate.getByTestId('menu.dish-1')).toContainText('Allergene nicht angegeben');
    await shot('UJ-03.S5', 'MenuPlan', mirjam);
    await tuesday.getByTestId('menu.pick-1').click();
    await tuesday.getByTestId('menu.none').check();
    await tuesday.getByTestId('menu.dish-1').fill('Pouletgeschnetzeltes mit Nudeln');
    await page.getByTestId('menu.save').click();
    await expect(plate.getByTestId('menu.dish-1')).toContainText('Pouletgeschnetzeltes mit Nudeln');
    await expect(plate.getByTestId('menu.dish-1')).toContainText('Enthält: keine der aufgeführten Gruppen');

    // Tuesday's kitchen list: Leo alone has the red badge, Ben's tag stands there without highlight.
    await at(server, '2026-11-17T07:00');
    await page.goto('/kitchen');
    await expect(page.getByTestId('kitchen.day')).toHaveText('Dienstag, 17.11.2026');
    const vegetarian = page.getByTestId('kitchen.menu-2');
    await expect(vegetarian.getByTestId('kitchen.dish')).toHaveText(DISH);
    await expect(vegetarian.getByTestId('kitchen.allergens')).toHaveText('Enthält: Erdnüsse, Sellerie');
    const guest = (name: string) => page.getByTestId('kitchen.guest').filter({ hasText: name });
    await expect(guest(LEO.name).getByTestId('kitchen.alarm')).toHaveText('Anaphylaxie: Erdnüsse im Menü');
    await expect(page.getByTestId('kitchen.alarm')).toHaveCount(1);
    await expect(guest(BEN.name).getByTestId('kitchen.tag')).toHaveText('Milch');
    await expect(page.getByTestId('kitchen.inMenu')).toHaveCount(0);
    await shot('UJ-03.S5', 'Kitchen');

    // Nobody but the kitchen and the school admin writes the menu.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    // Four days have passed since she signed in.
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    for (const who of [mirjam, lukas]) {
      const rpc = await rawRpc(who.request, server.url);
      const m = MenuServiceDefinition.methods.saveMenuWeek;
      const request = m.requestType.fromPartial({ idempotencyKey: key(), monday: day(2026, 11, 23) });
      expect(await codeOf(firstValueFrom(rpc.transport.request(MenuServiceDefinition, m, request)))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
      rpc.close();
    }
  });
});
