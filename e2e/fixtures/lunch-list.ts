import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MealMenu, MealPeriod } from '../../frontend/src/gen/schulkern/meals/v1/meals';
import { StaffMealServiceDefinition } from '../../frontend/src/gen/schulkern/meals/v1/menu';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { SITES, day, key, lunchSites, mealCall } from './meals';
import { childId, staffId } from './lists';
import { seed } from './seed';

// The lunch list (UJ-03.S88, S89): the lunch of children and of adults from Tuesday 2027-01-12 on, entered by the office.

const TUESDAY = day(2027, 1, 12);

/** The children of a site, by the classes that the seed puts at the second one. */
export const childrenAt = (site: string) =>
  seed.roster.students.filter(
    (s) => (site === SITES.spielhausen) === seed.grids.secondSiteClasses.some((c) => c.name === s.class),
  );

/** Both sites with lunch from Monday to Friday; the answer names their IDs. */
export async function lunchEveryDay(admin: Page, server: Server): Promise<Record<string, string>> {
  const ids = await lunchSites(admin, server);
  const { settings } = await mealCall(admin, server, 'getMealSettings', {});
  const sites = settings!.sites.map((s) => ({ ...s, weekdays: [1, 2, 3, 4, 5] }));
  await mealCall(admin, server, 'saveMealSettings', { idempotencyKey: key(), settings: { ...settings, sites } });
  return ids;
}

/** Signs children up by weekday. */
export async function childrenEat(
  office: Page,
  server: Server,
  lunches: readonly { name: string; weekdays: number[]; menu?: MealMenu }[],
): Promise<void> {
  for (const { name, weekdays, menu = MealMenu.MEAL_MENU_STANDARD } of lunches) {
    const studentId = await withRpc(office, server, (rpc) => childId(rpc, name));
    const plan = { weekdays, menu, period: MealPeriod.MEAL_PERIOD_YEAR, firstDay: TUESDAY };
    await mealCall(office, server, 'subscribeMeals', { idempotencyKey: key(), studentId, plan });
  }
}

/** Signs an adult up by weekday at a site. */
export async function adultEats(
  office: Page,
  server: Server,
  name: string,
  weekdays: number[],
  siteId: string,
): Promise<void> {
  const { saveStaffSubscription: save } = StaffMealServiceDefinition.methods;
  await withRpc(office, server, async (rpc) => {
    const personId = await staffId(rpc, name);
    const menu = MealMenu.MEAL_MENU_STANDARD;
    const request = { idempotencyKey: key(), personId, weekdays, menu, siteId, firstDay: TUESDAY };
    await firstValueFrom(
      rpc.transport.request(StaffMealServiceDefinition, save, save.requestType.fromPartial(request)),
    );
  });
}
