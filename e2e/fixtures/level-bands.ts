import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { withRpc } from './catalog';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { setUpLevels } from './grids';
import { createModule, epochOf, moduleId, moveWindow, offer } from './warnings';
import { enrolFor, studentIds } from './week';

/**
 * The preconditions of the workload targets per level (slice 2D.25; UJ-17.S83, E64, UJ-16.S40, S41, E32, E33), written through
 * the domain services as the school admin or the coach: the levels of UJ-17.S71 (*Unterstufe*, *Mittelstufe*, *Oberstufe* next
 * to *Spielgruppe* and *Kindergarten*), the bands of the levels, the targets of plans and the offerings that make Mael's plan.
 */
/** Nora of the journeys: the student of the seed with her persona (named *Norah* in the roster). */
export const NORA = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;

const catalog = CatalogServiceDefinition;
const coach = CoachServiceDefinition;

/** The day of UJ-17.S83 and E64: Epoch 2's window is open. */
export const BANDS_DAY = '2026-10-06T09:00:00+02:00';
/** The day of UJ-16.S40, S41 and E32: Epoch 3's window is open (the window is moved by the set-up, as in the other journeys). */
export const EPOCH3_DAY = '2026-12-08T09:00:00+01:00';
/** UJ-16.E33: the level by hand is set, then Epoch 4's window opens. */
export const LEVEL_DAY = '2027-01-11T09:00:00+01:00';
export const EPOCH4_DAY = '2027-02-01T09:00:00+01:00';

/** The levels of the school after UJ-17.S71, in the order of their grades. */
export const LEVELS = ['Spielgruppe', 'Kindergarten', ...seed.grids.levels.map((l) => l.name)];
/** The defaults every level shows until it has bands of its own, as its row reads them. */
export const DEFAULTS = '16–18 · 22–24 · 28';
/** The bands the school admin sets for *Mittelstufe* in UJ-17.S83, in tenths of a WS. */
export const MITTEL_BANDS: readonly (readonly [number, number])[] = [
  [160, 180],
  [200, 220],
];
export const MITTEL_TEXT = '16–18 · 20–22';

/** The ID of a level by name, as the school admin reads the bands of the levels. */
export async function levelId(rpc: RawRpc, name: string): Promise<string> {
  const all = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listLevelWorkloadBands, {}));
  return all.levels.find((l) => l.name === name)!.levelId;
}

/** Saves the whole list of the bands of a level (in tenths of a WS) as the school admin. */
export async function saveBands(
  rpc: RawRpc,
  level: string,
  bands: readonly (readonly [number, number])[],
): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveLevelWorkloadBands, {
      idempotencyKey: crypto.randomUUID(),
      opened: undefined,
      levelId: await levelId(rpc, level),
      bands: bands.map(([fromTenths, toTenths]) => ({ fromTenths, toTenths })),
    }),
  );
}

/** What a call of SetTargetBand answers: `<code>:<message>` of a refusal, undefined when it succeeded. */
export async function setTarget(
  rpc: RawRpc,
  student: string,
  epochId: string,
  target: { band: number } | { from: number; to: number },
): Promise<string | undefined> {
  try {
    await firstValueFrom(
      rpc.transport.request(coach, coach.methods.setTargetBand, {
        idempotencyKey: crypto.randomUUID(),
        studentId: student,
        epochId,
        band: 'band' in target ? target.band : 0,
        target: 'from' in target ? { fromTenths: target.from, toTenths: target.to } : undefined,
      }),
    );
    return undefined;
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return `${failure.code}:${failure.message}`;
  }
}

/** The plan of a student as her coach reads it: the target, whether it is an individual one, the minimum and the bands. */
export async function planOf(rpc: RawRpc, student: string, epochId: string) {
  const got = await firstValueFrom(
    rpc.transport.request(coach, coach.methods.getCoacheePlan, { studentId: student, epochId }),
  );
  return {
    target: `${got.plan!.targetMinTenths}-${got.plan!.targetMaxTenths}`,
    individual: got.plan!.targetIndividual,
    minimum: got.minimumTenths,
    bands: got.bands.map((b) => `${b.minTenths}-${b.maxTenths}`),
  };
}

/** The audit rows of the bands of the levels as "before → after", oldest first. */
export async function bandAudit(page: Page, server: Server): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const trail = await firstValueFrom(
      rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
        from: undefined,
        to: undefined,
        actorUserId: '',
        actions: ['SETTINGS_CHANGED'],
        overridesOnly: false,
        pageToken: '',
        limit: 0,
      }),
    );
    return trail.entries
      .filter((e) => e.field === 'level_workload_bands')
      .map((e) => `${e.before} → ${e.after}`)
      .reverse();
  });
}

/** The JSON the trail stores for bands in tenths: [["16.0","18.0"],…]. */
export const stored = (bands: readonly (readonly [number, number])[]): string =>
  JSON.stringify(bands.map(([from, to]) => [(from / 10).toFixed(1), (to / 10).toFixed(1)]));

/** Mael's plan of Epoch 3 (UJ-16.S41): four offerings of 10, 9, 1 and 0.5 WS, which make `20.5 WS`; the one of `1 WS` is removed in E32. */
export const MAEL_OFFERINGS = [
  { title: 'Werkstatt Holz', tenths: 100, weekday: 1 },
  { title: 'Atelier Farbe', tenths: 90, weekday: 2 },
  { title: 'Lesezeit', tenths: 10, weekday: 3 },
  { title: 'Rechenspiele', tenths: 5, weekday: 4 },
] as const;

export interface BandsWorld {
  leo: string;
  mael: string;
  nora: string;
  epoch2: string;
  epoch3: string;
  /** The offering IDs by title (Mael's plan). */
  offerings: Record<string, string>;
}

/**
 * The school admin's set-up: the levels, and the ids of the students and epochs. With `plans`, the Epoch 2 plans of Leo, Mael and
 * Nora get the band 22–24 (the second default band) before *Mittelstufe* gets its own bands; with `mittel`, *Mittelstufe* gets
 * the bands of UJ-17.S83; with `mael`, the window of Epoch 3 is moved around the day and the offerings of Mael's plan are
 * written, which he is enrolled in (the plan of `20.5 WS` on the lowest band of his level); `window` moves that window alone.
 */
export async function bandsWorld(
  admin: RawRpc,
  options: { plans: boolean; mittel: boolean; mael: boolean; window?: boolean },
): Promise<BandsWorld> {
  await setUpLevels(admin);
  const ids = await studentIds(admin);
  const epoch2 = (await epochOf(admin, 2)).id;
  const world: BandsWorld = {
    leo: ids.get('Leo Keller')!,
    mael: ids.get('Mael Wyss')!,
    nora: ids.get(NORA.name)!,
    epoch2,
    epoch3: (await epochOf(admin, 3)).id,
    offerings: {},
  };
  if (options.plans) {
    for (const student of [world.leo, world.mael, world.nora]) {
      const refused = await setTarget(admin, student, epoch2, { band: 2 });
      if (refused) throw new Error(`the set-up band was refused: ${refused}`);
    }
  }
  if (options.mittel) await saveBands(admin, 'Mittelstufe', MITTEL_BANDS);
  if (options.mael || options.window) world.epoch3 = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  if (options.mael) {
    for (const m of MAEL_OFFERINGS) {
      await createModule(admin, m.title, '', ModuleKind.MODULE_KIND_GUIDED, m.tenths);
      world.offerings[m.title] = await offer(admin, await moduleId(admin, m.title), 'Lukas Meier', {
        epochId: world.epoch3,
        weekday: m.weekday,
        firstWindow: 1,
        lastWindow: 1,
      });
      await enrolFor(admin, world.mael, world.offerings[m.title]!);
    }
  }
  return world;
}

/** What a raw call of SaveLevelWorkloadBands answers: `<code>:<message>` of a refusal, undefined when it succeeded. */
export async function saveRefusal(
  rpc: RawRpc,
  level: string,
  bands: readonly (readonly [number, number])[],
): Promise<string | undefined> {
  try {
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.saveLevelWorkloadBands, {
        idempotencyKey: crypto.randomUUID(),
        opened: undefined,
        levelId: level,
        bands: bands.map(([fromTenths, toTenths]) => ({ fromTenths, toTenths })),
      }),
    );
    return undefined;
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return `${failure.code}:${failure.message}`;
  }
}

/** The defaults as the trail stores them. */
export const DEFAULT_PAIRS: readonly (readonly [number, number])[] = [
  [160, 180],
  [220, 240],
  [280, 280],
];

/** Removes Mael's enrolment in an offering on his behalf, inside the window (the coach's or the school admin's call). */
export async function withdrawFor(rpc: RawRpc, student: string, epochId: string, offeringId: string): Promise<void> {
  const view = await firstValueFrom(
    rpc.transport.request(coach, coach.methods.getCoacheePlan, { studentId: student, epochId }),
  );
  const enrolment = view.plan!.enrolments.find((e) => e.offeringId === offeringId)!;
  await firstValueFrom(
    rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.withdraw, {
      idempotencyKey: crypto.randomUUID(),
      studentId: student,
      enrolmentId: enrolment.id,
      sendRequest: false,
      requestReason: '',
      overrideReason: '',
    }),
  );
}

/** Submits a student's plan on her behalf (the school admin's or the coach's call). */
export async function submitFor(rpc: RawRpc, student: string, epochId: string): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.submitPlan, {
      idempotencyKey: crypto.randomUUID(),
      studentId: student,
      epochId,
    }),
  );
}
