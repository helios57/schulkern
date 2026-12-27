import type { Locator, Page } from '@playwright/test';
import { firstValueFrom, toArray } from 'rxjs';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { PlanOverviewServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plan_overview';
import { withRpc } from './catalog';
import { type ExtraWorld, LEO, extraWorld } from './extra-windows';
import type { Server } from './harness';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';
import { enrolFor } from './week';

/**
 * The preconditions of the overview of the week plans (issue 457; UJ-16.S81 to S84, E81), written through the domain services as the school admin:
 * Leo's class is on *Mittelstufe Spielhausen* (08:15–09:45, 10:15–11:45, 13:30–15:00). In Epoch 3 he has *Werken* on Tuesday morning, *Kochen* of
 * another grid over lunch and *Fotografie* without a fixed time; the *Mittelstufe* has the overview. Epoch 3 runs from 2027-01-11.
 */
const service = PlanOverviewServiceDefinition;
const people = MasterDataServiceDefinition;

export const RUNNING_DAY = '2027-01-11T08:00:00+01:00';

export async function setOverview(admin: RawRpc, level: string, enabled: boolean): Promise<void> {
  const { levels } = await firstValueFrom(admin.transport.request(service, service.methods.listPlanOverviewLevels, {}));
  await firstValueFrom(
    admin.transport.request(service, service.methods.savePlanOverviewLevel, {
      idempotencyKey: crypto.randomUUID(),
      levelId: levels.find((l) => l.name === level)!.levelId,
      enabled,
    }),
  );
}

export async function overviewWorld(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  levels: readonly string[] = ['Mittelstufe'],
): Promise<ExtraWorld> {
  const w = await extraWorld(server, mail, newPage);
  await withRpc(w.office, server, async (admin) => {
    for (const offering of Object.values(w.offerings)) await enrolFor(admin, w.leo, offering);
    for (const level of levels) await setOverview(admin, level, true);
  });
  // The window closes and the draw runs before the epoch begins.
  await server.clock.set('2026-12-11T18:01:00+01:00');
  await server.quiesce();
  await server.clock.set(RUNNING_DAY);
  await server.quiesce();
  return w;
}

/** The office enrols a new child in Leo's class, with Lukas Meier as her coach; returns her ID. */
export async function newChild(admin: RawRpc, firstName: string, lastName: string): Promise<string> {
  const { classes } = await firstValueFrom(admin.transport.request(people, people.methods.listClasses, {}));
  const { coaches } = await firstValueFrom(admin.transport.request(people, people.methods.getCoaching, { siteId: '' }));
  const made = await firstValueFrom(
    admin.transport.request(people, people.methods.createStudent, {
      idempotencyKey: crypto.randomUUID(),
      firstName,
      lastName,
      birthDate: undefined,
      enteredOn: undefined,
      locale: 'de-CH',
      email: '',
      grade: 5,
      classId: classes.find((c) => c.name === LEO.class)!.id,
      coachUserId: coaches.find((c) => c.name === 'Lukas Meier')!.userId,
      guardians: [],
    }),
  );
  return made.id;
}

/** The office gives a child another coach. */
export async function coachOf(admin: RawRpc, studentId: string, coach: string): Promise<void> {
  const { coaches } = await firstValueFrom(admin.transport.request(people, people.methods.getCoaching, { siteId: '' }));
  await firstValueFrom(
    admin.transport.request(people, people.methods.moveCoachees, {
      idempotencyKey: crypto.randomUUID(),
      studentIds: [studentId],
      coachUserId: coaches.find((c) => c.name === coach)!.userId,
      message: '',
      undoable: false,
    }),
  );
}

/** The block of a child. */
export const block = (page: Page, name: string): Locator =>
  page.locator(`[data-e2e="overview.child"][data-name="${name}"]`);

/** What the windows of a day of a block say, in their order. */
export async function dayOf(child: Locator, weekday: number): Promise<string[]> {
  const cells = await child
    .locator(`[data-e2e="overview.day"][data-day="${weekday}"]`)
    .getByTestId('overview.cell')
    .allTextContents();
  return cells.map((c) => c.replace(/\s+/g, ' ').trim());
}

/** The names on the page, in their order. */
export async function names(page: Page): Promise<string[]> {
  return (await page.getByTestId('overview.child.open').allTextContents()).map((n) => n.trim());
}

/** Asks for the overview of every child, or for a file, past the page. */
export async function askAll(rpc: RawRpc): Promise<string[]> {
  const everybody = { siteId: '', levelId: '', coachUserId: '', classId: '' };
  const pieces = await firstValueFrom(
    rpc.transport
      .request(service, service.methods.getPlanOverview, { epochId: '', choice: everybody, studentIds: [] })
      .pipe(toArray()),
  );
  return pieces.flatMap((p) => p.children).map((c) => c.studentId);
}

export async function askPdf(rpc: RawRpc, studentIds: string[]): Promise<number> {
  const pieces = await firstValueFrom(
    rpc.transport.request(service, service.methods.exportWeekPlans, { epochId: '', studentIds }).pipe(toArray()),
  );
  return pieces[0]!.file!.rows;
}

export { LEO };
