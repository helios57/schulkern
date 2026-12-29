import { type Locator, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { DayPart, StaffPlanServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { dayWorld, day } from './daysheet';
import type { Server } from './harness';
import { rawRpc } from './rpc';
import { moduleId } from './warnings';
import { staffPlans, twoSites } from './staff-plan';

/**
 * The preconditions of the day sheet of the team (issue 565; UJ-17.S245 to S250): the world of the day sheet on Monday 2026-11-02 with the two sites, and the
 * staff plan: Petra Lang works in Lernwil, Lukas Meier there in the morning and in Spielhausen in the afternoon, Simon Hunziker in Spielhausen.
 */
const service = StaffPlanServiceDefinition;
const { DAY_PART_MORNING: AM, DAY_PART_MIDDAY: MID, DAY_PART_AFTERNOON: PM } = DayPart;
const TODAY = day('2026-11-02');

export async function teamWorld(
  server: Server,
  admin: Page,
): Promise<{ offering: string; module: string; history: string }> {
  const { world } = await dayWorld(server, admin);
  await twoSites(admin, server);
  const rpc = await rawRpc(admin.request, server.url);
  const at = { weekday: 1, level: 'Orientierungsschule' };
  try {
    await staffPlans(rpc, TODAY, [
      { ...at, name: 'Petra Lang', site: 'Lernwil' },
      { ...at, name: 'Lukas Meier', site: 'Lernwil', parts: [AM, MID] },
      { ...at, name: 'Lukas Meier', site: 'Spielhausen', parts: [PM] },
      { ...at, name: 'Simon Hunziker', site: 'Spielhausen' },
    ]);
    const module = await moduleId(rpc, 'Mathematik: Prozentrechnen');
    return { offering: world.offerings['mathe']!, module, history: world.offerings['geschichte']! };
  } finally {
    rpc.close();
  }
}

/** How many absences the staff plan has. */
export async function absencesOf(admin: Page, server: Server): Promise<number> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    const list = await firstValueFrom(rpc.transport.request(service, service.methods.listStaffPlans, { week: TODAY }));
    return list.weeks.flatMap((w) => w.absences).length;
  } finally {
    rpc.close();
  }
}

/** The weekday an offering is stored with. */
export async function weekdayOf(admin: Page, server: Server, offeringId: string): Promise<number> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    const catalog = CatalogServiceDefinition;
    const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }));
    return got.offering!.fields!.weekday;
  } finally {
    rpc.close();
  }
}

/** Moves an offering to another weekday, as its teacher or the school admin does. */
export async function moveTo(admin: Page, server: Server, offeringId: string, weekday: number): Promise<void> {
  const rpc = await rawRpc(admin.request, server.url);
  try {
    const catalog = CatalogServiceDefinition;
    const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId }));
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.updateOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        fields: { ...got.offering!.fields!, weekday },
        message: '',
        overrideReason: '',
        preview: false,
        teacherId: '',
      }),
    );
  } finally {
    rpc.close();
  }
}

/** Opens the view *Team* at Lernwil with the *Orientierungsschule*. */
export async function openTeam(page: Page): Promise<void> {
  await page.goto('/modules/daysheet/team');
  await page.getByTestId('td.site').selectOption('Lernwil');
  await page.getByTestId('td.level').selectOption('Orientierungsschule');
  await expect(rowOf(page, 'Petra L.')).toBeVisible();
}

export const rowOf = (page: Page, name: string): Locator =>
  page.locator(`[data-e2e="td.row"]:has([data-e2e="td.name"]:text-is("${name}"))`);

/** The n-th block of a person, from 1. */
export const block = (page: Page, name: string, n: number): Locator =>
  rowOf(page, name)
    .getByTestId('td.cell')
    .nth(n - 1);

/** Chooses who stands in for the open lesson. */
export async function standIn(page: Page, name: string): Promise<void> {
  const open = page.getByTestId('td.open.item');
  await open.getByTestId('td.sub').selectOption({ label: name });
  await open.getByTestId('td.sub.save').click();
}
