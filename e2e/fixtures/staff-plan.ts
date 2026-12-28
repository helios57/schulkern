import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  DayPart,
  StaffPlanServiceDefinition,
  type StaffSlot,
} from '../../frontend/src/gen/schulkern/core/v1/staff_plan';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { setUpSites } from './grids';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';

/** The staff plan of UJ-09 (slice 7B.2). The day is the fixture instant, Monday 2027-01-11; the school has the sites Lernwil and Spielhausen. */
const service = StaffPlanServiceDefinition;
const [AM, MID, PM] = [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON];

/** The two sites of the school, entered by the school admin through the settings. */
export async function twoSites(admin: Page, server: Server): Promise<void> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    await setUpSites(rpc);
  } finally {
    rpc.close();
  }
}

/** Monday to Friday morning and midday, Tuesday and Thursday also the afternoon. */
const WEEK: readonly [number, DayPart][] = [1, 2, 3, 4, 5].flatMap((d) =>
  ([AM, MID, ...(d === 2 || d === 4 ? [PM] : [])] as DayPart[]).map((p) => [d, p] as [number, DayPart]),
);

/** Enters that week for people from today on, as the office does, at a site and with a level by their names. */
export async function planned(
  office: Page,
  server: Server,
  people: readonly { name: string; site: string; level: string }[],
): Promise<void> {
  const rpc = await rawRpc(office.request, server.url);
  try {
    const list = await firstValueFrom(
      rpc.transport.request(service, service.methods.listStaffPlans, { week: { year: 2027, month: 1, day: 11 } }),
    );
    for (const p of people) {
      const person = list.withoutPlan.find((x) => `${x.firstName} ${x.lastName}` === p.name)!;
      const siteId = list.places!.sites.find((s) => s.name === p.site)!.id;
      const levelId = list.places!.levels.find((l) => l.name === p.level)?.id ?? '';
      const slots: StaffSlot[] = WEEK.map(([weekday, part]) => ({ weekday, part, siteId, levelId }));
      await firstValueFrom(
        rpc.transport.request(service, service.methods.saveStaffPlan, {
          idempotencyKey: crypto.randomUUID(),
          personId: person.id,
          expectedVersion: person.version,
          from: { year: 2027, month: 1, day: 11 },
          slots,
        }),
      );
    }
  } finally {
    rpc.close();
  }
}

/** Enters the weeks of people without a plan from a day on, as the office does: the parts of a weekday at a site and with a level by their names. */
export async function staffPlans(
  rpc: RawRpc,
  from: LocalDate,
  entries: readonly { name: string; weekday: number; site: string; level: string; parts?: readonly DayPart[] }[],
): Promise<void> {
  const list = await firstValueFrom(rpc.transport.request(service, service.methods.listStaffPlans, { week: from }));
  for (const name of new Set(entries.map((x) => x.name))) {
    const person = list.withoutPlan.find((x) => `${x.firstName} ${x.lastName}` === name)!;
    const slots = entries
      .filter((x) => x.name === name)
      .flatMap(({ weekday, site, level, parts }) =>
        (parts ?? [AM, MID, PM]).map((part) => ({
          weekday,
          part,
          siteId: list.places!.sites.find((s) => s.name === site)!.id,
          levelId: list.places!.levels.find((l) => l.name === level)!.id,
        })),
      );
    await firstValueFrom(
      rpc.transport.request(service, service.methods.saveStaffPlan, {
        idempotencyKey: crypto.randomUUID(),
        personId: person.id,
        expectedVersion: person.version,
        from,
        slots,
      }),
    );
  }
}

/** Enters that somebody of the plan is away for a part of a day of the week of 11 January. */
export async function away(office: Page, server: Server, name: string, day: LocalDate, part: DayPart): Promise<void> {
  const rpc = await rawRpc(office.request, server.url);
  try {
    const { weeks } = await firstValueFrom(
      rpc.transport.request(service, service.methods.listStaffPlans, { week: { year: 2027, month: 1, day: 11 } }),
    );
    const { person } = weeks.find((w) => `${w.person!.firstName} ${w.person!.lastName}` === name)!;
    await firstValueFrom(
      rpc.transport.request(service, service.methods.saveStaffAbsence, {
        idempotencyKey: crypto.randomUUID(),
        absenceId: '',
        expectedVersion: 0n,
        personId: person!.id,
        firstDay: day,
        lastDay: day,
        parts: [part],
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The row of a person in the table: her days, Monday to Friday. */
export async function expectWeek(page: Page, name: string, days: readonly string[]): Promise<void> {
  const row = page.getByTestId('staff.row').filter({ hasText: name });
  await expect(row.getByTestId('staff.row.day')).toHaveText([...days]);
}

/** Opens the form of a person from the list of those without a plan. */
export async function openPlan(page: Page, name: string): Promise<void> {
  await page.getByTestId('staff.without.row').filter({ hasText: name }).getByTestId('staff.without.plan').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`${name} planen`);
}

/** Presses the parts of a week in the form: "1 am mid, 2 pm". */
export async function press(page: Page, text: string): Promise<void> {
  const part: Record<string, DayPart> = { am: AM, mid: MID, pm: PM };
  for (const entry of text.split(', ')) {
    const [day, ...parts] = entry.split(' ');
    for (const p of parts) await page.getByTestId(`staff.form.slot.${day}.${part[p]}`).click();
  }
}

/** Shows the staff plan of one site; the page keeps the choice while somebody goes to a person and back. */
export async function chooseSite(page: Page, site: string): Promise<void> {
  await page.getByTestId('lists.filter.site').selectOption(site);
}
