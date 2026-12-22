import { GrpcError, GrpcStatus } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Band, Coachee, EpochChoice, GetCoacheePlanResponse } from '../../../../gen/schulkern/epochs/v1/coach';
import { PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { PlanModel, tenths } from '../plan/plan';

/** The state a coachee row shows. */
export type RowState = 'ok' | 'sub' | 'none' | 'back' | 'draft';

/** The state chip of a coachee: no plan, confirmed, submitted, sent back, or a draft the student works on. */
export function rowState(c: Coachee): RowState {
  if (!c.hasPlan) return 'none';
  if (c.state === PlanState.PLAN_STATE_CONFIRMED) return 'ok';
  if (c.state === PlanState.PLAN_STATE_SUBMITTED) return 'sub';
  return c.returned ? 'back' : 'draft';
}

/** The counts of the header: confirmed, submitted and without a plan. */
export function counts(list: readonly Coachee[]): { ok: number; sub: number; none: number } {
  const n = (s: RowState) => list.filter((c) => rowState(c) === s).length;
  return { ok: n('ok'), sub: n('sub'), none: n('none') };
}

/** "22–24" or "28" of a band in tenths, with the reader's decimal sign. */
export function bandText(min: number, max: number, decimal: string): string {
  return min === max ? tenths(min, decimal) : `${tenths(min, decimal)}–${tenths(max, decimal)}`;
}

/** The label of a band button of the school: "16–18", "28". */
export function bandLabel(b: Band, decimal: string): string {
  return bandText(b.minTenths, b.maxTenths, decimal);
}

/** The first letters of a name for the avatar. */
export function initials(name: string): string {
  return name
    .split(' ')
    .filter(Boolean)
    .map((p) => p.charAt(0))
    .slice(0, 2)
    .join('')
    .toUpperCase();
}

/** How a plan stands against the school's minimum and its band (the hint of the detail view). */
export type Standing = { kind: 'low'; missing: number } | { kind: 'under'; missing: number } | { kind: 'in' };

export function standing(plan: GetCoacheePlanResponse): Standing {
  const total = plan.plan?.totalTenths ?? 0;
  if (total < plan.minimumTenths) return { kind: 'low', missing: plan.minimumTenths - total };
  const min = plan.plan?.targetMinTenths ?? 0;
  return total < min ? { kind: 'under', missing: min - total } : { kind: 'in' };
}

/** The module windows of her grid no choice holds: "Mo 08:30", in the order of the week. */
export function freeWindows(model: PlanModel, day: (weekday: number) => string): string[] {
  return [1, 2, 3, 4, 5].flatMap((weekday) =>
    model
      .cells(weekday)
      .filter((c) => !c.window.fixed && !c.extra && c.held.length === 0)
      .map((c) => `${day(weekday)} ${c.window.startsAt}`),
  );
}

/**
 * An epoch whose enrolment window has not opened yet: a coachee without a plan reads *Noch kein Plan* there
 * instead of *Ohne Plan* (slice 2D.9; UJ-16.S30).
 */
export function notYet(epoch: Epoch | undefined): boolean {
  return epoch?.state === EpochState.EPOCH_STATE_PLANNED && !epoch.enrolmentClosed;
}

/** "2026/27": the school year of an epoch of the choice. */
export function yearLabel(c: EpochChoice): string {
  const first = c.yearFirstDay?.year ?? 0;
  const last = c.yearLastDay?.year ?? 0;
  return first === last ? String(first) : `${first}/${String(last % 100).padStart(2, '0')}`;
}

/**
 * The plan of a selected student: the coach's view (GetCoacheePlan: the coach of today and the school admin, who
 * act on it), else, when that is PERMISSION_DENIED, the read-only view every teacher has (GetStudentWeekPlan,
 * slice 2D.9). Any other error is the caller's.
 */
export async function planOrRead<T>(plan: () => Promise<T>, read: () => Promise<T>): Promise<T> {
  try {
    return await plan();
  } catch (e) {
    if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) return read();
    throw e;
  }
}

/** What decides whether the coach's view of a plan offers *Ausschreiben* or *Abmelden* on an enrolment. */
export interface RemovalFacts {
  /** The plan takes no actions: a past school year, or a teacher who only reads. */
  readOnly: boolean;
  /** The caller has the coach's view (GetCoacheePlan), also of a past school year. */
  asCoach: boolean;
  /** A teacher reported the enrolment (*Bitte abmelden*). */
  asked: boolean;
  planConfirmed: boolean;
  trial: boolean;
  wholeYear: boolean;
}

/**
 * In a plan that takes actions a trial goes at any time and an enrolment once the plan is confirmed, never one epoch of a whole-year series
 * alone; in the read-only plan of a school year that ended only what a teacher reported, and only for the coach (Withdraw).
 */
export function canRemove(f: RemovalFacts): boolean {
  if (f.readOnly) return f.asCoach && f.asked;
  return f.trial || (f.planConfirmed && !f.wholeYear);
}
