import { type Locator, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { gridId, setUpGrids, addGridOf } from './grids';
import type { Server } from './harness';
import { signIn, useSession } from './login';
import type { Mail } from './mail';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { UNLOCK_DAY } from './unlock';
import { clickIfNarrow } from './viewport';
import { createModule, moveWindow, offer } from './warnings';
import { studentIds } from './week';

/**
 * The preconditions of UJ-15.S61, S62, E61, E62, UJ-16.S70 and S71 (#215, #214), written through the domain services as the school admin:
 * Leo's class is on *Mittelstufe Spielhausen* (08:15–09:45, 10:15–11:45, 13:30–15:00) and the grid *Oberstufe Spielhausen* is unlocked
 * for him; its third window lies in the gap of his own grid. Epoch 3 takes enrolments.
 */
export const LEO = seed.roster.students.find((s) => s.name === 'Leo Keller')!;

/** The grid the school admin adds: its window 12:00–13:15 overlaps none of Leo's. */
export const LATE_GRID = {
  name: 'Oberstufe Spielhausen',
  site: seed.grids.grids[0]!.site,
  level: 'Oberstufe',
  windows: [
    { start: '08:00', end: '09:30' },
    { start: '10:00', end: '11:30' },
    { start: '12:00', end: '13:15' },
  ],
};

export interface ExtraWorld {
  office: Page;
  /** Mirjam Keller, who plans for Leo. */
  mirjam: Page;
  leo: string;
  epochId: string;
  otherGrid: string;
  /** Leo's own grid. */
  ownGrid: string;
  /** *Kochen* and *Fotografie* (no fixed time) of the other grid, *Werken* of his own. */
  offerings: Record<'Kochen' | 'Fotografie' | 'Werken', string>;
}

/** Shows the other grid to Leo, or takes it back. */
export async function unlockFor(admin: RawRpc, w: Pick<ExtraWorld, 'leo' | 'epochId' | 'otherGrid'>, unlock: boolean) {
  const plans = PlanServiceDefinition;
  await firstValueFrom(
    admin.transport.request(plans, plans.methods.setGridUnlock, {
      idempotencyKey: crypto.randomUUID(),
      studentId: w.leo,
      epochId: w.epochId,
      gridId: w.otherGrid,
      unlock,
    }),
  );
}

export async function extraWorld(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  mirjamsPage?: Page,
): Promise<ExtraWorld> {
  await server.clock.set(UNLOCK_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  try {
    await setUpGrids(admin);
    const otherGrid = await addGridOf(admin, LATE_GRID);
    const ownGrid = await gridId(admin, seed.grids.grids[0]!.name);
    const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
    const make = async (title: string, teacher: string, fields: Parameters<typeof offer>[3]) =>
      offer(admin, await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10), teacher, fields);
    const offerings = {
      Kochen: await make('Kochen', 'Petra Lang', {
        epochId,
        weekday: 2,
        firstWindow: 3,
        lastWindow: 3,
        gridId: otherGrid,
      }),
      Fotografie: await make('Fotografie', 'Petra Lang', { epochId, noFixedTime: true, gridId: otherGrid }),
      Werken: await make('Werken', 'Lukas Meier', {
        epochId,
        weekday: 2,
        firstWindow: 1,
        lastWindow: 1,
        gridId: ownGrid,
      }),
    };
    const leo = (await studentIds(admin)).get(LEO.name)!;
    await unlockFor(admin, { leo, epochId, otherGrid }, true);
    await server.quiesce();
    const mirjam = mirjamsPage ?? (await newPage());
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    return { office, mirjam, leo, epochId, otherGrid, ownGrid, offerings };
  } finally {
    admin.close();
  }
}

/** Leo's planner of Epoch 3 on Tuesday: below 900 px through the day tab. */
export async function leosPlanner(page: Page, w: ExtraWorld): Promise<void> {
  await page.goto(`/plan?epoch=${w.epochId}`);
  await page.getByTestId('plan.child').filter({ hasText: LEO.firstName }).click();
  await expect(page.getByTestId('planner.grid')).toContainText(seed.grids.grids[0]!.name);
  await clickIfNarrow(page.getByTestId('plan.day').nth(1));
}

/** The windows of Leo's own grid as the settings hold them: "2 08:15–09:45" …, by weekday and start. */
export async function gridWindows(admin: RawRpc, grid: string): Promise<string[]> {
  const svc = SettingsServiceDefinition;
  const { settings } = await firstValueFrom(admin.transport.request(svc, svc.methods.getSchoolSettings, {}));
  return settings!.timeWindows
    .filter((w) => w.gridId === grid)
    .map((w) => `${w.weekday} ${w.startsAt}–${w.endsAt}`)
    .sort();
}

/** The cells of a weekday that show, by their time, as a list reads them from the top. */
export const timesOf = (page: Page, cell: 'plan.cell' | 'week.cell' | 'coach.cell', weekday: number): Locator =>
  page.locator(`[data-e2e="${cell}"][data-day="${weekday}"] .sk-pl-time`);

/** The extra window of a weekday. */
export const extraCell = (page: Page, cell: 'plan.cell' | 'week.cell' | 'coach.cell', weekday: number): Locator =>
  page.locator(`[data-e2e="${cell}"][data-day="${weekday}"][data-window="extra"]`);

/** The offering stands in the frame of another grid: two points in the dark accent colour of the theme on all four sides. */
export async function framed(card: Locator, yes: boolean): Promise<void> {
  const accent = await card.page().evaluate(() => {
    const probe = document.createElement('i');
    probe.style.setProperty('color', 'var(--sk-accent-text)');
    document.body.append(probe);
    const colour = getComputedStyle(probe).color;
    probe.remove();
    return colour;
  });
  if (yes) {
    await expect(card).toHaveCSS('border-top-color', accent);
    await expect(card).toHaveCSS('border-left-width', '2px');
  } else await expect(card).not.toHaveCSS('border-top-color', accent);
}
