import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  SetGuardianFlagsRequest,
  MasterDataServiceDefinition,
  PersonKind,
  PersonStatus,
} from '../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { MealMenu, MealPeriod, MealServiceDefinition } from '../../frontend/src/gen/schulkern/meals/v1/meals';
import { setUpSites } from './grids';
import type { Server } from './harness';
import { expect } from './index';
import { rawRpc } from './rpc';
import { seed } from './seed';

// The lunch journeys (UJ-03, feature meals) play in November 2026, before the fixture instant of the seed.

/** Leo Keller, Mirjam's younger child, and Nora, as the roster names them. */
export const LEO = seed.roster.students.find((s) => s.firstName === 'Leo' && s.lastName === 'Keller')!;
export const NORA = seed.roster.students.find((s) => s.persona === 'UP-03')!;

/** Sets the server's clock to a time of the winter of 2026 in Zurich ("2026-11-10T07:40") and lets due jobs run. */
export async function at(server: Server, local: string): Promise<void> {
  await server.clock.set(`${local}:00+01:00`);
  await server.quiesce();
}

type Methods = typeof MealServiceDefinition.methods;

/** A raw call of MealService as the person of the page. */
export async function mealCall<M extends keyof Methods>(
  page: Page,
  server: Server,
  method: M,
  request: Parameters<Methods[M]['requestType']['fromPartial']>[0],
): Promise<ReturnType<Methods[M]['responseType']['fromPartial']>> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const m = MealServiceDefinition.methods[method];
    const message = (m.requestType.fromPartial as (o: typeof request) => object)(request);
    return (await firstValueFrom(rpc.transport.request(MealServiceDefinition, m as never, message as never))) as never;
  } finally {
    rpc.close();
  }
}

export const day = (year: number, month: number, d: number) => ({ year, month, day: d });
export const key = () => crypto.randomUUID();

/** The student ID of one of the guardian's children. */
export async function childId(guardian: Page, server: Server, firstName: string): Promise<string> {
  const family = await mealCall(guardian, server, 'getFamilyMeals', {});
  return family.children.find((c) => c.firstName === firstName)!.studentId;
}

/** Leo's subscription of UJ-03.S11 without the form: Tuesday and Thursday, vegetarian, from 3 November, until Christmas or per month. */
export async function subscribeLeo(
  guardian: Page,
  server: Server,
  period = MealPeriod.MEAL_PERIOD_UNTIL_CHRISTMAS,
): Promise<string> {
  const studentId = await childId(guardian, server, LEO.firstName);
  await mealCall(guardian, server, 'subscribeMeals', {
    idempotencyKey: key(),
    studentId,
    plan: {
      weekdays: [2, 4],
      menu: MealMenu.MEAL_MENU_VEGETARIAN,
      period,
      firstDay: day(2026, 11, 3),
    },
  });
  return studentId;
}

/** The site of a kitchen view or a list, by its name. */
export const SITES = { lernwil: 'Lernwil', spielhausen: 'Spielhausen' } as const;

/**
 * The setting of UJ-03.S12 without the form: the two sites of the school (Leo's and Mael's class at Spielhausen), lunch on Monday,
 * Tuesday and Thursday at Spielhausen and on Monday, Tuesday and Friday at Lernwil, and the period *Monat* on offer.
 */
export async function lunchSites(admin: Page, server: Server): Promise<Record<string, string>> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    await setUpSites(rpc);
  } finally {
    rpc.close();
  }
  const settings = (await mealCall(admin, server, 'getMealSettings', {})).settings!;
  const saved = await mealCall(admin, server, 'saveMealSettings', {
    idempotencyKey: key(),
    settings: {
      ...settings,
      periods: [...settings.periods, MealPeriod.MEAL_PERIOD_MONTH],
      sites: settings.sites.map((s) => ({ ...s, weekdays: s.name === SITES.spielhausen ? [1, 2, 4] : [1, 2, 5] })),
    },
  });
  return Object.fromEntries(saved.settings!.sites.map((s) => [s.name, s.siteId]));
}

/** Who eats on the kitchen list, by name and in this order; the tags beside a name do not matter here. */
export async function expectGuests(kitchen: Page, names: readonly string[]): Promise<void> {
  await expect(kitchen.getByTestId('kitchen.guest')).toContainText([...names]);
  await expect(kitchen.getByTestId('kitchen.guest')).toHaveCount(names.length);
}

/** Moves the class of a student to another site, as the school admin does in the settings. */
export async function moveClass(admin: Page, server: Server, className: string, siteId: string): Promise<void> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    const { settings } = await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    );
    const { classes } = await firstValueFrom(
      rpc.transport.request(MasterDataServiceDefinition, MasterDataServiceDefinition.methods.listClasses, {}),
    );
    const id = classes.find((c) => c.name === className)!.id;
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.saveSchoolSettings, {
        idempotencyKey: key(),
        expectedVersion: settings!.version,
        section: {
          $case: 'sites',
          sites: { sites: settings!.sites, classes: [{ id, siteId, fromSiteId: '' }], rooms: [], travel: [] },
        },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** Takes the right *Rechnungen* from every guardian of a student. */
export async function nobodyPays(admin: Page, server: Server, student: string): Promise<void> {
  const rpc = await rawRpc(admin.request, server.url);
  const people = MasterDataServiceDefinition;
  try {
    const { rows } = await firstValueFrom(
      rpc.transport.request(people, people.methods.listPeople, {
        kind: PersonKind.PERSON_KIND_GUARDIAN,
        query: student.split(' ').at(-1)!,
        classId: '',
        status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
        siteId: '',
        limit: 50,
      }),
    );
    for (const guardian of rows)
      for (const child of guardian.children.filter((c) => c.name === student))
        await firstValueFrom(
          rpc.transport.request(
            people,
            people.methods.setGuardianFlags,
            SetGuardianFlagsRequest.fromPartial({
              idempotencyKey: key(),
              reason: 'Entscheid vom Januar',
              studentId: child.studentId,
              guardianId: guardian.id,
              flags: {
                custody: true,
                academicView: true,
                billing: false,
                pickup: true,
                consentAuthority: true,
                infoOnly: false,
              },
            }),
          ),
        );
  } finally {
    rpc.close();
  }
}

/** The row of a day in the list *Einzelne Tage* ("12.11.2026"). */
export const mealDay = (page: Page, date: string): Locator => page.getByTestId(`meals.day-${date}`);

/** The lines under *Was verrechnet wird*, each as "text | calculation | amount". */
export async function expectLines(page: Page, lines: readonly string[]): Promise<void> {
  await expect(page.getByTestId('meals.bill.line')).toHaveText(
    lines.map(
      (l) =>
        new RegExp(
          String.raw`^\s*${l
            .split(' | ')
            .map(escape)
            .join(String.raw`\s*`)}\s*$`,
        ),
    ),
  );
}

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/ \| /g, '\\s*');
