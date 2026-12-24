import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { Coachee, GetCoacheePlanResponse } from '../../../../gen/schulkern/epochs/v1/coach';
import { GetWeekGridResponse, Plan, PlanState } from '../../../../gen/schulkern/epochs/v1/plans';
import { PlanModel } from '../plan/plan';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  bandLabel,
  bandText,
  canRemove,
  counts,
  freeWindows,
  initials,
  notYet,
  planOrRead,
  rowState,
  standing,
  yearLabel,
} from './coach';

const coachee = (extra: Partial<Coachee>): Coachee => ({
  studentId: 's',
  name: 'Nora Keller',
  className: 'OS 7/8',
  state: PlanState.PLAN_STATE_DRAFT,
  hasPlan: true,
  totalTenths: 190,
  targetMinTenths: 220,
  targetMaxTenths: 240,
  belowMinimum: false,
  returned: false,
  openDecisions: 0,
  override: false,
  bands: [],
  minimumTenths: 160,
  targetIndividual: false,
  gridId: 'g',
  coachingMissing: false,
  coachingEnabled: true,
  ...extra,
});

const detail = (total: number, min: number, minimum: number): GetCoacheePlanResponse => ({
  studentId: 's',
  name: 'Nora Keller',
  className: '',
  firstName: 'Nora',
  grid: undefined,
  plan: { totalTenths: total, targetMinTenths: min, targetMaxTenths: min + 20 } as Plan,
  minimumTenths: minimum,
  bands: [],
  band: 0,
  hasPlan: true,
  coachName: '',
  readOnly: false,
  level: undefined,
  gridUnlocks: undefined,
  removalRequests: [],
  lastYearTarget: undefined,
});

describe('the coach list (UJ-16.S2)', () => {
  it('reads the state of a row and counts the header', () => {
    const list = [
      coachee({ state: PlanState.PLAN_STATE_CONFIRMED }),
      coachee({ state: PlanState.PLAN_STATE_SUBMITTED }),
      coachee({ state: PlanState.PLAN_STATE_SUBMITTED }),
      coachee({ hasPlan: false }),
      coachee({ returned: true }),
      coachee({}),
    ];
    expect(list.map(rowState)).toEqual(['ok', 'sub', 'sub', 'none', 'back', 'draft']);
    expect(counts(list)).toEqual({ ok: 1, sub: 2, none: 1 });
  });

  it('writes bands and initials', () => {
    expect(bandText(220, 240, ',')).toBe('22–24');
    expect(bandText(280, 280, ',')).toBe('28');
    expect(bandText(165, 175, '.')).toBe('16.5–17.5');
    expect(bandLabel({ index: 2, minTenths: 220, maxTenths: 240 }, ',')).toBe('22–24');
    expect(initials('Nora Keller')).toBe('NK');
    expect(initials('  ')).toBe('');
  });
});

describe('the standing of a plan (UJ-16.S4, E4)', () => {
  it('is below the school minimum, below the target or within it', () => {
    expect(standing(detail(145, 160, 160))).toEqual({ kind: 'low', missing: 15 });
    expect(standing(detail(190, 220, 160))).toEqual({ kind: 'under', missing: 30 });
    expect(standing(detail(190, 160, 160))).toEqual({ kind: 'in' });
  });

  it('lists the module windows no choice holds', () => {
    const grid = {
      windows: [
        { weekday: 1, position: 1, startsAt: '08:30', endsAt: '09:30', fixed: false, label: '' },
        { weekday: 1, position: 2, startsAt: '09:45', endsAt: '10:45', fixed: false, label: '' },
        { weekday: 1, position: 3, startsAt: '11:00', endsAt: '11:45', fixed: true, label: 'Coaching' },
      ],
      extraWindows: [],
      offerings: [],
    } as unknown as GetWeekGridResponse;
    const model = new PlanModel(grid, { enrolments: [], selfModules: [] } as unknown as Plan);
    expect(freeWindows(model, (d) => `T${d}`)).toEqual(['T1 08:30', 'T1 09:45']);
  });
});

describe('the epoch choice (UJ-16.S30)', () => {
  const epoch = (state: EpochState, enrolmentClosed: boolean) => ({ state, enrolmentClosed }) as Epoch;

  it('reads «Noch kein Plan» only before the window of an epoch opened', () => {
    expect(notYet(epoch(EpochState.EPOCH_STATE_PLANNED, false))).toBe(true);
    expect(notYet(epoch(EpochState.EPOCH_STATE_PLANNED, true))).toBe(false);
    expect(notYet(epoch(EpochState.EPOCH_STATE_ENROLMENT_OPEN, false))).toBe(false);
    expect(notYet(epoch(EpochState.EPOCH_STATE_DONE, false))).toBe(false);
    expect(notYet(undefined)).toBe(false);
  });

  it('names the school year of an epoch', () => {
    const day = (year: number) => ({ year, month: 8, day: 17 });
    const choice = (first: number, last: number) => ({
      epoch: undefined,
      yearFirstDay: day(first),
      yearLastDay: day(last),
      currentYear: true,
    });
    expect(yearLabel(choice(2026, 2027))).toBe('2026/27');
    expect(yearLabel(choice(2099, 2100))).toBe('2099/00');
    expect(yearLabel(choice(2026, 2026))).toBe('2026');
  });
});

describe('the plan of a selected student (UJ-16.S31)', () => {
  it('takes the coach’s view when it answers: the school admin keeps her actions', async () => {
    let read = 0;
    const got = await planOrRead(
      async () => 'coach',
      async () => {
        read++;
        return 'read';
      },
    );
    expect(got).toBe('coach');
    expect(read).toBe(0);
  });

  it('falls back to the read-only view only on PERMISSION_DENIED', async () => {
    const denied = async (): Promise<string> => {
      throw new GrpcError(GrpcStatus.PERMISSION_DENIED, 'coachee');
    };
    expect(await planOrRead(denied, async () => 'read')).toBe('read');
    const broken = async (): Promise<string> => {
      throw new GrpcError(GrpcStatus.INTERNAL, 'x');
    };
    await expect(planOrRead(broken, async () => 'read')).rejects.toBeInstanceOf(GrpcError);
  });
});

describe('the removal of an enrolment in the coach’s view (UJ-16.S50, E61)', () => {
  const facts = { readOnly: false, asCoach: true, asked: false, planConfirmed: true, trial: false, wholeYear: false };

  it('offers it in a confirmed plan and for a trial, never for one epoch of a whole-year series', () => {
    expect(canRemove(facts)).toBe(true);
    expect(canRemove({ ...facts, planConfirmed: false })).toBe(false);
    expect(canRemove({ ...facts, planConfirmed: false, trial: true })).toBe(true);
    expect(canRemove({ ...facts, wholeYear: true, asked: true })).toBe(false);
  });

  it('offers it in a past school year only for what a teacher reported, and only to the coach', () => {
    const past = { ...facts, readOnly: true };
    expect(canRemove(past)).toBe(false);
    expect(canRemove({ ...past, asked: true })).toBe(true);
    expect(canRemove({ ...past, asked: true, wholeYear: true })).toBe(true);
    expect(canRemove({ ...past, asked: true, asCoach: false })).toBe(false);
    expect(canRemove({ ...past, trial: true })).toBe(false);
  });
});
