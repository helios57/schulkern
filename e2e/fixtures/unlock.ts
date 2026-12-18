import { type Locator, type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { withRpc } from './catalog';
import { addGridOf, setUpGrids } from './grids';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { createModule, moduleId, moveWindow, offer } from './warnings';
import { clickIfNarrow } from './viewport';

/**
 * The preconditions of the unlock of another level (slice 2D.13; UJ-16.S33, E24, E25, E26, UJ-17.S75), written through
 * the domain services as the school admin: the grids of UJ-17.S69, the grid *Oberstufe Spielhausen* with *Fotografie* and
 * *Schach* (both Thursday 13:15–14:45, Petra Lang) and, on the Standardraster, *Schulgarten*. The day is 2026-12-08,
 * when the window of Epoch 3 is open.
 */
export const UNLOCK_DAY = '2026-12-08T09:00:00+01:00';

/** *Oberstufe Spielhausen*: site *Spielhausen*, level *Oberstufe*, Monday to Friday `08:00–09:30`, `10:00–11:30`, `13:15–14:45`. */
export const OBERSTUFE_SPIELHAUSEN = {
  name: 'Oberstufe Spielhausen',
  site: seed.grids.grids[0]!.site,
  level: 'Oberstufe',
  windows: [
    { start: '08:00', end: '09:30' },
    { start: '10:00', end: '11:30' },
    { start: '13:15', end: '14:45' },
  ],
};

export interface UnlockWorld {
  grids: Record<string, string>;
  epochId: string;
  /** The offering IDs by module title. */
  offerings: Record<string, string>;
}

/** The grids and the offerings of the unlock journeys. */
export async function unlockWorld(admin: RawRpc): Promise<UnlockWorld> {
  const grids = await setUpGrids(admin);
  grids[OBERSTUFE_SPIELHAUSEN.name] = await addGridOf(admin, OBERSTUFE_SPIELHAUSEN);
  const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  const offerings: Record<string, string> = {};
  await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
  offerings['Schulgarten'] = await offer(admin, await moduleId(admin, 'Schulgarten'), 'Simon Hunziker', {
    epochId,
    weekday: 4,
    firstWindow: 4,
    lastWindow: 4,
  });
  for (const title of ['Fotografie', 'Schach']) {
    await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10);
    // The same teacher in the same window: TEACHER_BUSY, which the school admin releases with a reason.
    offerings[title] = await offer(
      admin,
      await moduleId(admin, title),
      'Petra Lang',
      { epochId, weekday: 4, firstWindow: 3, lastWindow: 3, gridId: grids[OBERSTUFE_SPIELHAUSEN.name]! },
      false,
    );
    await firstValueFrom(
      admin.transport.request(CatalogServiceDefinition, CatalogServiceDefinition.methods.releaseOffering, {
        idempotencyKey: crypto.randomUUID(),
        offeringId: offerings[title],
        overrideReason: 'Zwei Angebote im selben Fenster',
      }),
    );
  }
  return { grids, epochId, offerings };
}

/** A cell of the planner by weekday and window. */
export const cell = (page: Page, day: number, window: number): Locator =>
  page.locator(`[data-e2e="plan.cell"][data-day="${day}"][data-window="${window}"]`);

/** The titles of the choices of a cell. */
export const titlesIn = (c: Locator): Locator => c.getByTestId('plan.option.title');

/** Shows Thursday: below 900 px through its tab, from there the whole week is visible. */
export async function showThursday(page: Page): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(3);
  await clickIfNarrow(tab);
}

/** The audit rows of an action as "before → after", oldest first. */
export async function unlockAudit(page: Page, server: Server, action: string): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const trail = await firstValueFrom(
      rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
        from: undefined,
        to: undefined,
        actorUserId: '',
        actions: [action],
        overridesOnly: false,
        pageToken: '',
        limit: 0,
      }),
    );
    return trail.entries.map((e) => `${e.before} → ${e.after}`).reverse();
  });
}

/** What a raw call of SetGridUnlock answers: the gRPC code, or undefined when it succeeded. */
export async function unlockCode(
  rpc: RawRpc,
  student: string,
  epochId: string,
  gridId: string,
  unlock = true,
): Promise<number | undefined> {
  const plans = PlanServiceDefinition;
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.setGridUnlock, {
        idempotencyKey: crypto.randomUUID(),
        studentId: student,
        epochId,
        gridId,
        unlock,
      }),
    );
    return undefined;
  } catch (error) {
    return (error as { code?: number }).code;
  }
}

/** Like `unlockCode`, with the reason: `<code>:<message>` of a refusal, undefined when the call succeeded. */
export async function unlockRefusal(
  rpc: RawRpc,
  student: string,
  epochId: string,
  gridId: string,
): Promise<string | undefined> {
  const plans = PlanServiceDefinition;
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.setGridUnlock, {
        idempotencyKey: crypto.randomUUID(),
        studentId: student,
        epochId,
        gridId,
        unlock: true,
      }),
    );
    return undefined;
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return `${failure.code}:${failure.message}`;
  }
}

/** The texts of a person's notification list; an empty list is an empty answer (`noticeTexts` expects a first entry). */
export async function noticeList(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.list').or(page.getByTestId('notifications.empty'))).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

/** What a raw call of UnlockGridForStudents answers: a refusal as `<code>:<message>`, else the unlocked count and the skips by student. */
export interface ManyAnswer {
  refusal?: string;
  unlocked?: number;
  /** The reason each student is skipped by, by student ID; the unlocked ones are left out. */
  skipped: Record<string, string>;
  choices: string[];
}

export async function unlockMany(
  rpc: RawRpc,
  students: string[],
  epochId: string,
  gridId: string,
  preview = false,
): Promise<ManyAnswer> {
  const plans = PlanServiceDefinition;
  try {
    const answer = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.unlockGridForStudents, {
        idempotencyKey: crypto.randomUUID(),
        studentIds: students,
        epochId,
        gridId,
        preview,
      }),
    );
    return {
      unlocked: answer.unlocked,
      skipped: Object.fromEntries(answer.results.filter((r) => r.skipped !== '').map((r) => [r.studentId, r.skipped])),
      choices: answer.choices.map((c) => c.name),
    };
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return { refusal: `${failure.code}:${failure.message}`, skipped: {}, choices: [] };
  }
}
