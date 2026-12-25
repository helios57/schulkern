import { type Locator, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { Role } from '../../frontend/src/gen/schulkern/core/v1/session';
import {
  type NewWeekPlanArea,
  type NewWeekPlanTask,
  type WeekPlan,
  WeekPlanServiceDefinition,
  WeekPlanSettingsServiceDefinition,
} from '../../frontend/src/gen/schulkern/weekplans/v1/weekplans';
import { localDate } from './dates';
import type { Server } from './harness';
import { studentId, withRpc } from './health';
import { openEntry } from './nav';
import type { RawRpc } from './rpc';

// The week plans of the children (feature weekplans; UJ-16.S100 to S106, UJ-15.S90, S91): written through the calls of the school admin. It is another thing
// than the week of an epoch plan (weekplans.ts).

const plans = WeekPlanServiceDefinition;
const settings = WeekPlanSettingsServiceDefinition;
const view = Role.ROLE_UNSPECIFIED;

/** The levels of the fixtures that Lukas Meier's coachees are on: Leo and Mael, and those with a login. */
export const LEVELS = ['Primarschule', 'Orientierungsschule'] as const;
export const AREAS = ['Lesen', 'Schreiben', 'Rechnen', 'Franz/Sonstiges'];

/** A picture as a file of the device. */
export const PICTURE = {
  name: 'buch.png',
  mimeType: 'image/png',
  buffer: Buffer.from(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
    'base64',
  ),
};

/** A task by its text, or with more than that. */
export type Written = string | (Partial<Omit<NewWeekPlanTask, 'steps'>> & { text: string; steps?: string[] });

function task(t: Written): NewWeekPlanTask {
  const { steps = [], ...rest } = typeof t === 'string' ? { text: t } : t;
  return {
    id: '',
    important: false,
    goal: '',
    material: '',
    link: '',
    takenFrom: '',
    pictureId: '',
    table: undefined,
    ...rest,
    steps: steps.map((text) => ({ id: '', text, done: false })),
  };
}

export const area = (name: string, ...tasks: Written[]): NewWeekPlanArea => ({ id: '', name, tasks: tasks.map(task) });

/** Switches week plans on for levels, with the four areas. */
export async function levelsOn(admin: RawRpc, names: readonly string[] = LEVELS): Promise<void> {
  const { levels } = await firstValueFrom(admin.transport.request(settings, settings.methods.listWeekPlanLevels, {}));
  for (const name of names) {
    const level = levels.find((l) => l.name === name)!;
    await firstValueFrom(
      admin.transport.request(settings, settings.methods.saveWeekPlanLevel, {
        idempotencyKey: crypto.randomUUID(),
        levelId: level.levelId,
        enabled: true,
        areas: AREAS,
        rowVersion: level.rowVersion,
      }),
    );
  }
}

/** Writes a plan of a child; released unless it is a draft. Returns it as its coach reads it. */
export async function writePlan(
  rpc: RawRpc,
  child: string,
  [first, last]: readonly [string, string],
  areas: NewWeekPlanArea[],
  draft = false,
): Promise<WeekPlan> {
  const student = await studentId(rpc, child);
  const { planId } = await firstValueFrom(
    rpc.transport.request(plans, plans.methods.saveWeekPlan, {
      idempotencyKey: crypto.randomUUID(),
      studentId: student,
      planId: '',
      rowVersion: 0n,
      firstDay: localDate(first),
      lastDay: localDate(last),
      areas,
      leftOut: [],
      release: !draft,
    }),
  );
  const read = plans.methods.getWeekPlans;
  return (await firstValueFrom(rpc.transport.request(plans, read, { studentId: student, planId, view }))).plan!;
}

/** Ticks off the tasks and steps with these texts. */
export async function tick(rpc: RawRpc, plan: WeekPlan, ...texts: string[]): Promise<void> {
  const send = (taskId: string, stepId: string) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.tickWeekPlanTask, {
        idempotencyKey: crypto.randomUUID(),
        taskId,
        stepId,
        done: true,
        view,
      }),
    );
  for (const t of plan.areas.flatMap((a) => a.tasks)) {
    if (texts.includes(t.text)) await send(t.id, '');
    for (const s of t.steps) if (texts.includes(s.text)) await send(t.id, s.id);
  }
}

/** Runs something as the school admin whose page it is. */
export const asAdmin = <T>(page: Page, server: Server, run: (rpc: RawRpc) => Promise<T>): Promise<T> =>
  withRpc(page, server, run);

/** Opens *Wochenplan* in the menu. */
export async function openWeekPlans(page: Page): Promise<void> {
  await openEntry(page, 'weekTasks');
  await expect(page).toHaveURL(/\/week-plans$/);
}

/** The row of a child in the overview. */
export const row = (page: Page, name: string): Locator =>
  page.getByTestId('weekplans.row').filter({ has: page.getByTestId('weekplans.row.name').filter({ hasText: name }) });

/** A task on the page of a plan. */
export const taskOf = (page: Page, text: string): Locator =>
  page.getByTestId('weekplan.task').filter({ has: page.getByTestId('weekplan.task.text').filter({ hasText: text }) });

/** An area on the page of a plan. */
export const areaOf = (page: Page, name: string): Locator =>
  page.getByTestId('weekplan.area').filter({ has: page.getByTestId('weekplan.area.name').filter({ hasText: name }) });

/** The tasks of the form by area: "Lesen: Buch, Heft". */
export async function formOf(page: Page): Promise<string[]> {
  const out: string[] = [];
  for (const a of await page.getByTestId('planform.area').all()) {
    const texts: string[] = [];
    for (const t of await a.getByTestId('planform.task.text').all()) texts.push(await t.inputValue());
    out.push(`${await a.getByTestId('planform.area.name').inputValue()}: ${texts.join(', ')}`);
  }
  return out;
}
