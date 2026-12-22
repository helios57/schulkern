import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import {
  CoachingRepeat,
  CoachingServiceDefinition,
  type CoachingAppointment,
  type SaveCoachingAppointmentResponse,
} from '../../frontend/src/gen/schulkern/epochs/v1/coaching';
import { coachingOf, saveCoaching, standardWindows } from './coaching';
import { NORA } from './coach';
import { gridId, setUpGrids } from './grids';
import { plannerWorld } from './planner';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { enrolFor, studentIds } from './week';

/**
 * The preconditions of the coaching appointments (slice 2F.9d; UJ-16.S56, E46, E47, UJ-15.S49, E36), written as the school admin
 * through the domain services: the grids of UJ-17.S69, the offerings of UJ-15 (Handarbeit on Tue W3) and, with `settings`, the
 * coaching settings of UJ-17.S90 (*Standardraster*: on, Tue and Thu W3 marked, at most 2 per week, parents told; *Mittelstufe
 * Spielhausen*: on, only the child told).
 */
export const COACHING_DAY = '2026-10-06T09:00:00+02:00';

const coaching = CoachingServiceDefinition;

export interface CoachingWorld {
  nora: string;
  mael: string;
  ben: string;
  /** The offering IDs by key (`handarbeit` …). */
  offerings: Record<string, string>;
}

/** UJ-17.S90's settings, written as the school admin (the grids of UJ-17.S69 stand). */
export async function coachingSettings(admin: RawRpc): Promise<void> {
  const standard = await gridId(admin, seed.grids.defaultName);
  const windows = (await standardWindows(admin)).filter(
    (w) => !w.fixed && w.start === '11:00' && [2, 4].includes(w.weekday),
  );
  await saveCoaching(admin, {
    gridId: standard,
    enabled: true,
    windowIds: windows.map((w) => w.id),
    maxPerWeek: 2,
    notifyGuardians: true,
  });
  const spielhausen = await gridId(admin, seed.grids.grids[0]!.name);
  await saveCoaching(admin, {
    gridId: spielhausen,
    enabled: true,
    windowIds: [],
    maxPerWeek: 0,
    notifyGuardians: false,
  });
  await coachingOf(admin, spielhausen);
}

/** The set-up; `settings` switches Coaching-Termine on as UJ-17.S90 does. */
export async function coachingWorld(admin: RawRpc, options: { settings: boolean }): Promise<CoachingWorld> {
  const world = await plannerWorld(admin);
  await setUpGrids(admin);
  await withoutLernzeit(admin, world);
  const ids = await studentIds(admin);
  if (options.settings) await coachingSettings(admin);
  return {
    nora: ids.get(NORA.name)!,
    mael: ids.get('Mael Wyss')!,
    ben: ids.get('Ben Aeschlimann')!,
    offerings: world.offerings,
  };
}

/** Nora is enrolled in *Handarbeit* (Tue W3). */
export async function noraHandarbeit(admin: RawRpc, world: CoachingWorld): Promise<void> {
  await enrolFor(admin, world.nora, world.offerings['handarbeit']!);
}

/** The ID of a window of the *Standardraster* by weekday and start. */
export async function windowOf(admin: RawRpc, weekday: number, start: string): Promise<string> {
  return (await standardWindows(admin)).find((w) => w.weekday === weekday && w.start === start && !w.fixed)!.id;
}

/** A weekly appointment of the caller for one student in a window of the grid, from a day, with a note. */
export function weekly(
  student: string,
  grid: string,
  weekday: number,
  windowId: string,
  first: [number, number, number],
  note = '',
): CoachingAppointment {
  return {
    id: '',
    coachUserId: '',
    coachName: '',
    gridId: grid,
    weekday,
    windowId,
    startsAt: '',
    endsAt: '',
    repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
    firstDay: { year: first[0], month: first[1], day: first[2] },
    lastDay: undefined,
    note,
    overrideReason: '',
    studentIds: [student],
    studentNames: [],
    rowVersion: 0n,
    overlap: false,
    overlapOfferingIds: [],
    inHolidays: false,
    startsInEpoch: false,
    endsInEpoch: false,
  };
}

/** Calls SaveCoachingAppointment. */
export function saveAppointment(
  rpc: RawRpc,
  appointment: CoachingAppointment,
  options: { reason?: string; checkOnly?: boolean } = {},
): Promise<SaveCoachingAppointmentResponse> {
  return firstValueFrom(
    rpc.transport.request(coaching, coaching.methods.saveCoachingAppointment, {
      idempotencyKey: crypto.randomUUID(),
      appointment,
      checkOnly: options.checkOnly ?? false,
      overrideReason: options.reason ?? '',
      fromDay: undefined,
    }),
  );
}

/** Calls ListCoachingAppointments for a student of the epoch being planned. */
export function listAppointments(rpc: RawRpc, studentId: string) {
  return firstValueFrom(
    rpc.transport.request(coaching, coaching.methods.listCoachingAppointments, {
      studentId,
      coachUserId: '',
      epochId: '',
    }),
  );
}

/** Calls DeleteCoachingAppointment. */
export function deleteAppointment(rpc: RawRpc, appointmentId: string) {
  return firstValueFrom(
    rpc.transport.request(coaching, coaching.methods.deleteCoachingAppointment, {
      appointmentId,
      idempotencyKey: crypto.randomUUID(),
      fromDay: undefined,
    }),
  );
}

/**
 * The study time *Lernzeit* of Lukas Meier on Tue W3 (UJ-15 precondition 2) is not part of the coaching journeys: the coach teaches
 * nothing in the window of the appointments, so only the overlaps the steps name are warned about.
 */
export async function withoutLernzeit(
  admin: RawRpc,
  world: CoachingWorld | { offerings: Record<string, string> },
): Promise<void> {
  await firstValueFrom(
    admin.transport.request(CatalogServiceDefinition, CatalogServiceDefinition.methods.cancelOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId: world.offerings['lernzeit']!,
      overrideReason: '',
      message: '',
      preview: false,
      onlyIfEmpty: false,
    }),
  );
}
