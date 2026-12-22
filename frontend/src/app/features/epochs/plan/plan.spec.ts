import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  EnrolmentStatus,
  GetWeekGridResponse,
  Plan,
  PlanState,
  RestoreObstacle,
  RestoredModule,
} from '../../../../gen/schulkern/epochs/v1/plans';
import type { I18n } from '../../../core/i18n/i18n';
import {
  PlanModel,
  bound,
  choosable,
  confirmedHint,
  epochOver,
  epochTag,
  mayChange,
  planConfirmed,
  removalOver,
  toldOf,
  undoOf,
  takesEnrolments,
  tenths,
  trialChip,
  waitsToOpen,
  weekdayOf,
} from './plan';

const epochOf = (state: EpochState, extra: Partial<Epoch> = {}): Epoch => ({
  id: 'e',
  number: 3,
  state,
  closingWeekNow: false,
  enrolmentClosed: false,
  overridden: false,
  offeringCount: 0,
  releasedCount: 0,
  yearPlanningOpen: false,
  dates: undefined,
  enrolmentFrom: undefined,
  ...extra,
});

describe('the epoch choice of the year planning (slice 2D.21)', () => {
  const day = { year: 2026, month: 8, day: 17 };

  it('takes enrolments inside the window and, before it, from the date of the year planning', () => {
    expect(takesEnrolments(epochOf(EpochState.EPOCH_STATE_ENROLMENT_OPEN))).toBe(true);
    expect(takesEnrolments(epochOf(EpochState.EPOCH_STATE_PLANNED, { yearPlanningOpen: true }))).toBe(true);
    expect(takesEnrolments(epochOf(EpochState.EPOCH_STATE_PLANNED))).toBe(false);
    expect(takesEnrolments(undefined)).toBe(false);
    expect(waitsToOpen(epochOf(EpochState.EPOCH_STATE_PLANNED))).toBe(true);
    expect(waitsToOpen(epochOf(EpochState.EPOCH_STATE_PLANNED, { yearPlanningOpen: true }))).toBe(false);
    expect(waitsToOpen(epochOf(EpochState.EPOCH_STATE_PLANNED, { enrolmentClosed: true }))).toBe(false);
    expect(waitsToOpen(undefined)).toBe(false);
  });

  it('tags an epoch as open, closed, or from the first day it takes enrolments', () => {
    expect(epochTag(epochOf(EpochState.EPOCH_STATE_PLANNED, { yearPlanningOpen: true })).key).toBe('plan.epochs.open');
    expect(epochTag(epochOf(EpochState.EPOCH_STATE_RUNNING)).key).toBe('plan.epochs.closed');
    expect(epochTag(epochOf(EpochState.EPOCH_STATE_PLANNED, { enrolmentClosed: true })).key).toBe('plan.epochs.closed');
    expect(epochTag(epochOf(EpochState.EPOCH_STATE_PLANNED, { enrolmentFrom: day }))).toEqual({
      key: 'plan.epochs.from',
      params: { date: '17.08.2026' },
      tone: 'neutral',
    });
    expect(
      epochTag(epochOf(EpochState.EPOCH_STATE_PLANNED, { dates: { enrolmentFirstDay: day } as Epoch['dates'] })).params,
    ).toEqual({ date: '17.08.2026' });
  });

  it('offers the epochs that have not ended', () => {
    const list = [epochOf(EpochState.EPOCH_STATE_DONE), epochOf(EpochState.EPOCH_STATE_RUNNING)];
    expect(choosable(list)).toEqual([list[1]]);
  });
});

const window = (weekday: number, position: number, fixed = false) => ({
  weekday,
  position,
  startsAt: '08:30',
  endsAt: '09:30',
  fixed,
  label: fixed ? 'Coaching' : '',
});

const offering = (id: string, weekday: number, first: number, last: number, kind = ModuleKind.MODULE_KIND_GUIDED) =>
  Offering.fromPartial({
    id,
    moduleTitle: id,
    moduleKind: kind,
    fields: { weekday, firstWindow: first, lastWindow: last },
  });

const enrolment = (id: string, offeringId: string, status = EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED) => ({
  id,
  offeringId,
  status,
  warnings: [],
});

/** Tuesday: W1, W2, a fixed block as W3, W4 and W5; Monday W1 and W2. */
const grid = GetWeekGridResponse.fromPartial({
  windows: [window(1, 1), window(1, 2), window(2, 1), window(2, 2), window(2, 3, true), window(2, 4), window(2, 5)],
  offerings: [
    offering('math', 2, 1, 1),
    offering('geo', 2, 2, 2),
    offering('lern', 2, 2, 2, ModuleKind.MODULE_KIND_STUDY_TIME),
    offering('holz', 2, 4, 5),
    offering('mon', 1, 1, 1),
  ],
});

const plan = (enrolments: ReturnType<typeof enrolment>[], total = 0, moduleCount = 0) =>
  Plan.fromPartial({ targetMinTenths: 220, targetMaxTenths: 240, totalTenths: total, enrolments, moduleCount });

describe('the planner model', () => {
  it('lists the windows of a day with their options and the fixed block', () => {
    const cells = new PlanModel(grid, plan([])).cells(2);
    expect(cells.map((c) => c.window.position)).toEqual([1, 2, 3, 4, 5]);
    expect(cells[1].options.map((o) => o.id)).toEqual(['geo', 'lern']);
    expect(cells[2].window.fixed).toBe(true);
    expect(cells[2].options).toEqual([]);
    expect(cells.every((c) => !c.chosen)).toBe(true);
  });

  it('shows a choice in its window and an offering over two windows covering the second', () => {
    const cells = new PlanModel(grid, plan([enrolment('e1', 'geo'), enrolment('e2', 'holz')])).cells(2);
    expect(cells[1].chosen?.id).toBe('geo');
    expect(cells[1].enrolment?.id).toBe('e1');
    expect(cells[1].covered).toBe(false);
    expect(cells[3].chosen?.id).toBe('holz');
    expect(cells[3].covered).toBe(false);
    expect(cells[4].chosen?.id).toBe('holz');
    expect(cells[4].covered).toBe(true);
    expect(cells[4].options).toEqual([]);
  });

  it('counts the windows of a day that hold a choice, a covered one too, without the fixed block', () => {
    const m = new PlanModel(grid, plan([enrolment('e1', 'geo'), enrolment('e2', 'holz')]));
    expect(m.progress(2)).toBe('3/4');
    expect(m.progress(1)).toBe('0/2');
    expect(new PlanModel(grid, plan([enrolment('e1', 'mon')])).progress(1)).toBe('1/2');
  });

  it('leaves a removed enrolment and an offering the grid lacks out', () => {
    const m = new PlanModel(
      grid,
      plan([enrolment('e1', 'geo', EnrolmentStatus.ENROLMENT_STATUS_CANCELLED), enrolment('e2', 'gone')]),
    );
    expect(m.progress(2)).toBe('0/4');
    expect(m.modules).toBe(0);
  });

  it('counts modules without Lernzeit, the places asked for and what is missing to the band', () => {
    const m = new PlanModel(
      grid,
      plan(
        [
          enrolment('e1', 'geo'),
          enrolment('e2', 'lern'),
          enrolment('e3', 'holz', EnrolmentStatus.ENROLMENT_STATUS_REQUESTED),
        ],
        190,
        2,
      ),
    );
    expect(m.modules).toBe(2);
    expect(m.requested).toBe(1);
    expect(m.missingTenths).toBe(30);
    expect(m.percent).toBe(79);
    expect(new PlanModel(grid, plan([], 250)).missingTenths).toBe(0);
    expect(new PlanModel(grid, plan([], 250)).percent).toBe(100);
  });

  it('has an empty meter without a band', () => {
    expect(new PlanModel(grid, Plan.fromPartial({})).percent).toBe(0);
  });
});

describe('a trial', () => {
  const trial = (status: EnrolmentStatus) => ({ ...enrolment('t', 'geo', status), trial: true });

  it('is marked while it waits and after it was accepted, and not when it is regular', () => {
    expect(trialChip(undefined)).toBeUndefined();
    expect(trialChip({ ...trial(EnrolmentStatus.ENROLMENT_STATUS_PENDING), trial: false } as never)).toBeUndefined();
    expect(trialChip(trial(EnrolmentStatus.ENROLMENT_STATUS_PENDING) as never)).toEqual({
      key: 'plan.trial.waiting',
      tone: 'warn',
    });
    expect(trialChip(trial(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED) as never)).toEqual({
      key: 'plan.trial',
      tone: 'ok',
    });
  });

  it('shows the module count of the server, which leaves out a trial and Lernzeit', () => {
    const m = new PlanModel(
      grid,
      plan([enrolment('e1', 'math'), enrolment('e2', 'lern'), trial(EnrolmentStatus.ENROLMENT_STATUS_PENDING)], 0, 1),
    );
    expect(m.modules).toBe(1);
  });
});

describe('the figures', () => {
  it('writes WS with a decimal comma, a point in English', () => {
    expect(tenths(190, ',')).toBe('19');
    expect(tenths(195, ',')).toBe('19,5');
    expect(tenths(195, '.')).toBe('19.5');
    expect(tenths(0, ',')).toBe('0');
  });

  it('finds the weekday of a day, 0 for a weekend', () => {
    expect(weekdayOf(2026, 10, 9)).toBe(5);
    expect(weekdayOf(2026, 9, 28)).toBe(1);
    expect(weekdayOf(2026, 10, 10)).toBe(0);
    expect(weekdayOf(2026, 10, 11)).toBe(0);
  });

  it('shows a waitlisted place as a note on the choice that holds the window, and as the choice when nothing else does', () => {
    const waitlisted = enrolment('w', 'math', EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED);
    const both = new PlanModel(grid, plan([waitlisted, enrolment('g', 'lern')])).cells(2)[0];
    // math (W1) and lern (W2) are in different windows: the waitlisted one alone holds W1.
    expect(both.held.map((h) => h.offering.id)).toEqual(['math']);
    expect(both.waiting).toEqual([]);
    const sameWindow = grid.offerings.find((o) => o.id === 'math')!;
    const rival = Offering.fromPartial({
      id: 'rival',
      moduleTitle: 'rival',
      fields: { weekday: 2, firstWindow: 1, lastWindow: 1 },
    });
    const model = new PlanModel(
      GetWeekGridResponse.fromPartial({ windows: grid.windows, offerings: [sameWindow, rival] }),
      plan([waitlisted, enrolment('r', 'rival')]),
    );
    const cell = model.cells(2)[0];
    expect(cell.held.map((h) => h.offering.id)).toEqual(['rival']);
    expect(cell.waiting.map((h) => h.offering.id)).toEqual(['math']);
  });
});

describe('an offering with its own time', () => {
  // Thursday W4 13:30-14:30 and W5 14:45-15:45; the own times of the journey UJ-15.E20 and E22.
  const win = (position: number, startsAt: string, endsAt: string) => ({
    weekday: 4,
    position,
    startsAt,
    endsAt,
    fixed: false,
    label: '',
  });
  const own = (id: string, startsAt: string, endsAt: string) =>
    Offering.fromPartial({
      id,
      moduleTitle: id,
      startsAt,
      endsAt,
      fields: { weekday: 4, ownStart: startsAt, ownEnd: endsAt },
    });
  const thursday = GetWeekGridResponse.fromPartial({
    windows: [win(4, '13:30', '14:30'), win(5, '14:45', '15:45')],
    offerings: [own('holz', '13:45', '15:15'), own('zeichnen', '14:30', '15:00'), own('lauf', '16:00', '16:45')],
  });

  it('is offered and held in every window its real times overlap, and in none that it only touches', () => {
    const model = new PlanModel(thursday, plan([enrolment('e1', 'holz'), enrolment('e2', 'zeichnen')]));
    const [w4, w5] = model.cells(4);
    expect(w4.options.map((o) => o.id)).toEqual(['holz']);
    expect(w5.options.map((o) => o.id)).toEqual(['holz', 'zeichnen']);
    expect(w4.held.map((h) => h.offering.id)).toEqual(['holz']);
    expect(w5.held.map((h) => h.offering.id)).toEqual(['holz', 'zeichnen']);
    expect(w4.covered || w5.covered).toBe(false);
  });

  it('is in no window when it begins after the last one', () => {
    const cells = new PlanModel(thursday, plan([enrolment('e3', 'lauf')])).cells(4);
    expect(cells.flatMap((c) => c.options.map((o) => o.id))).not.toContain('lauf');
    expect(cells.every((c) => c.held.length === 0)).toBe(true);
  });
});

describe('a confirmed plan', () => {
  const i18n = {
    t: (key: string, params?: Record<string, string>) => (params ? `${key}:${JSON.stringify(params)}` : key),
  } as unknown as I18n;
  const state = (s: PlanState) => Plan.fromPartial({ state: s });

  it('binds the student and her guardians, never staff acting for her', () => {
    expect(bound(state(PlanState.PLAN_STATE_CONFIRMED), '')).toBe(true);
    expect(bound(state(PlanState.PLAN_STATE_CONFIRMED), 'student-1')).toBe(false);
    expect(bound(state(PlanState.PLAN_STATE_SUBMITTED), '')).toBe(false);
    expect(bound(state(PlanState.PLAN_STATE_DRAFT), '')).toBe(false);
    expect(bound(undefined, '')).toBe(false);
  });

  it('names the way forward, with the child for a guardian', () => {
    expect(confirmedHint(i18n, undefined)).toBe('plan.confirmed.hint');
    expect(confirmedHint(i18n, { firstName: 'Leo' })).toBe('plan.confirmed.hint.guardian:{"name":"Leo"}');
  });

  it('shows the hint only to someone who could change the plan', () => {
    expect(mayChange(undefined)).toBe(true);
    expect(mayChange({ infoOnly: false, hasLogin: false })).toBe(true);
    expect(mayChange({ infoOnly: true, hasLogin: false })).toBe(false);
    expect(mayChange({ infoOnly: false, hasLogin: true })).toBe(false);
  });

  it('names no way forward once the epoch is over', () => {
    expect(epochOver(undefined)).toBe(false);
    expect(epochOver({ state: EpochState.EPOCH_STATE_PLANNED })).toBe(false);
    expect(epochOver({ state: EpochState.EPOCH_STATE_RUNNING })).toBe(false);
    expect(epochOver({ state: EpochState.EPOCH_STATE_DONE })).toBe(true);
  });

  it('knows the refusal of a change to a confirmed plan', () => {
    expect(planConfirmed(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'plan_confirmed'))).toBe(true);
    expect(planConfirmed(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'window_closed'))).toBe(false);
    expect(planConfirmed(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'plan_confirmed'))).toBe(false);
    expect(planConfirmed(new Error('plan_confirmed'))).toBe(false);
  });
});

describe('Rückgängig of a removal', () => {
  it('names the removal and whom it was made for, and offers nothing when nothing went', () => {
    expect(undoOf('leo', 'r1', ['Schach'])).toEqual({ student: 'leo', removal: 'r1', titles: ['Schach'] });
    expect(undoOf('leo', '', [])).toBeUndefined();
  });

  it('names every difference, and nothing for a module that is as it was', () => {
    const i18n = {
      t: (key: string, p: Record<string, string | number> = {}) => `${key}(${Object.values(p).join(' ')})`,
    } as unknown as I18n;
    const CONFIRMED = EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED;
    const PENDING = EnrolmentStatus.ENROLMENT_STATUS_PENDING;
    const REQUESTED = EnrolmentStatus.ENROLMENT_STATUS_REQUESTED;
    const WAITLISTED = EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED;
    for (const [module, lines] of [
      [{ status: CONFIRMED }, []],
      [{ status: PENDING, oldStatus: PENDING }, []],
      [{ status: PENDING, newWarnings: ['CLASH'] }, ['pending.why(X plan.undo.why.clash())']],
      [
        { status: PENDING, oldStatus: PENDING, newWarnings: ['CLASH', 'RULE_GRADE'] },
        ['pending.why(X plan.undo.why.clash(), plan.undo.why.rule())'],
      ],
      [{ status: PENDING }, ['pending(X)']],
      [{ status: REQUESTED }, ['requested(X)']],
      [{ status: CONFIRMED, oldStatus: WAITLISTED }, ['confirmed(X)']],
      [{ status: WAITLISTED, position: 5 }, ['waitlisted(X 5)']],
      [{ status: WAITLISTED, oldStatus: WAITLISTED, position: 5, oldPosition: 3 }, ['position(X 3 5)']],
      [{ status: WAITLISTED, oldStatus: WAITLISTED, position: 3, oldPosition: 3 }, []],
      [{ status: CONFIRMED, trial: true, newWarnings: ['CLASH'] }, ['trial(X plan.undo.why.clash())']],
      [{ status: CONFIRMED, accepted: true, newWarnings: ['CLASH'] }, ['covered(X plan.undo.why.clash())']],
      [{ status: CONFIRMED, newWarnings: ['CLASH'] }, ['beside(X plan.undo.why.clash())']],
      [
        { status: CONFIRMED, oldStatus: WAITLISTED, alternativeReturned: 'Theater' },
        ['confirmed(X)', 'returned(X Theater)'],
      ],
      [
        { status: WAITLISTED, position: 2, accepted: true, newWarnings: ['RULE_GRADE'] },
        ['waitlisted(X 2)', 'covered(X plan.undo.why.rule())'],
      ],
      [
        { status: CONFIRMED, timeChanged: true, roomChanged: true, alternativeGone: true },
        ['time(X)', 'room(X)', 'alternative(X)'],
      ],
      [{ back: false, missing: RestoreObstacle.RESTORE_OBSTACLE_OFFERING_GONE }, ['gone(X)']],
      [{ back: false, missing: RestoreObstacle.RESTORE_OBSTACLE_CHANGED }, ['touched(X)']],
      [{ back: false, missing: RestoreObstacle.RESTORE_OBSTACLE_EXPIRED }, ['expired(X)']],
    ] as [Parameters<typeof RestoredModule.fromPartial>[0], string[]][])
      expect(
        toldOf(i18n, [RestoredModule.fromPartial({ title: 'X', back: true, oldStatus: CONFIRMED, ...module })]),
      ).toEqual(lines.map((l) => `plan.undo.${l}`));
  });

  it('knows the answer for a removal that is over', () => {
    expect(removalOver(new GrpcError(GrpcStatus.NOT_FOUND, 'removal'))).toBe(true);
    expect(removalOver(new GrpcError(GrpcStatus.NOT_FOUND, 'enrolment'))).toBe(false);
    expect(removalOver(new Error('removal'))).toBe(false);
  });
});
