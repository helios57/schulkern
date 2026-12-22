import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Enrolment, EnrolmentStatus, GridWindow } from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18nKey } from '../../../core/i18n/i18n';
import { Cell, PlanModel, WEEKDAYS, gridLines, holds, offeringTitle, ownTimes, rivals } from './plan';

/** What an enrolment still waits for, as the week says it (UJ-02.E6); `undefined` for a confirmed one. */
export type WeekState = 'pending' | 'trialPending' | 'requested' | 'waitlisted' | 'trial' | undefined;

/** The state of an enrolment in *Meine Woche*. */
export function weekState(en: Enrolment | undefined): WeekState {
  if (!en) return undefined;
  switch (en.status) {
    case EnrolmentStatus.ENROLMENT_STATUS_PENDING:
      return en.trial ? 'trialPending' : 'pending';
    case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
      return 'requested';
    case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
      return 'waitlisted';
    default:
      return en.trial ? 'trial' : undefined;
  }
}

/** The label key of a state. */
export const WEEK_STATE_KEY: Readonly<Record<Exclude<WeekState, undefined>, I18nKey>> = {
  pending: 'plan.week.waits',
  trialPending: 'plan.trial.waiting',
  requested: 'plan.asked',
  waitlisted: 'plan.waitlisted',
  trial: 'plan.trial',
};

/** The epochs *Meine Woche* offers: those that are not over, by number. */
export function openEpochs(epochs: readonly Epoch[]): Epoch[] {
  return epochs.filter((e) => e.state !== EpochState.EPOCH_STATE_DONE);
}

/** The epoch *Meine Woche* opens on: the running one, else the first that is not over. */
export function defaultEpoch(epochs: readonly Epoch[]): Epoch | undefined {
  const open = openEpochs(epochs);
  return open.find((e) => e.state === EpochState.EPOCH_STATE_RUNNING) ?? open[0];
}

/** Whether a day (year, month, day) lies within the epoch's first and last day. */
export function runsOn(
  epoch: Epoch | undefined,
  day: { year: number; month: number; day: number } | undefined,
): boolean {
  const first = epoch?.dates?.firstDay;
  const last = epoch?.dates?.lastDay;
  if (!first || !last || !day) return false;
  const key = (d: { year: number; month: number; day: number }) => d.year * 10000 + d.month * 100 + d.day;
  return key(first) <= key(day) && key(day) <= key(last);
}

/** A module as a cell shows it. */
export interface WeekSlot {
  offering: Offering;
  /** The ID of the enrolment. */
  enrolment: string;
  state: WeekState;
  /** Its own time when it is not the window's ("12:00–13:15"). */
  when: string;
  /** The other choices it clashes with in this window. */
  doubled: string;
}

/** A window of a weekday with what the plan holds in it; a window an earlier module covers is left out. */
export interface WeekCell {
  cell: Cell;
  /** How many windows of the day the module spans (1 or 2). */
  span: number;
  /** Every module the window holds: two of them are a double booking, in an extra window their times may follow each other. */
  slots: WeekSlot[];
}

/**
 * The cells of a weekday: the windows with their module, the fixed blocks, the free windows and the extra windows that hold
 * something (`also` tells what else, a coaching appointment); an extra window to choose in shows only in the planner.
 */
export function weekCells(
  model: PlanModel,
  weekday: number,
  also: (w: GridWindow) => boolean = () => false,
): WeekCell[] {
  return model
    .cells(weekday)
    .filter((c) => !c.covered && (!c.extra || holds(c) || also(c.window)))
    .map((cell) => ({
      cell,
      span: cell.chosen?.fields ? Math.max(1, cell.chosen.fields.lastWindow - cell.chosen.fields.firstWindow + 1) : 1,
      slots: cell.held.map(({ offering, enrolment }) => ({
        offering,
        enrolment: enrolment.id,
        state: weekState(enrolment),
        when: ownTimes(offering, cell.window),
        doubled: rivals(cell, offering)
          .held.map((h) => offeringTitle(h.offering))
          .join(', '),
      })),
    }));
}

/** A cell of the drawn week: the line of the grid it begins on and how many lines it spans. */
export interface PlacedCell extends WeekCell {
  line: number;
  lines: number;
}

/**
 * The drawn week by weekday: a module over two windows spans the lines up to its last one, also over the extra window of another
 * weekday between them, but never over one of its own weekday.
 */
export function weekLayout(model: PlanModel, also: (w: GridWindow) => boolean): PlacedCell[][] {
  const days = WEEKDAYS.map((day) => weekCells(model, day, also));
  const line = gridLines([...model.grid.windows, ...days.flat().map((c) => c.cell.window)]);
  return days.map((cells) =>
    cells.map((c, i) => {
      const w = c.cell.window;
      const last = model.grid.windows.find((x) => x.weekday === w.weekday && x.position === w.position + c.span - 1);
      const next = cells[i + 1];
      const to = Math.min(last ? line(last) : line(w), next ? line(next.cell.window) - 1 : Infinity);
      return { ...c, line: line(w), lines: c.span > 1 ? Math.max(1, to - line(w) + 1) : 1 };
    }),
  );
}

/** The confirmed modules of a weekday in the order of their start, each once: *Als Nächstes*. */
export function dayModules(model: PlanModel, weekday: number): Offering[] {
  const list = weekCells(model, weekday)
    .flatMap((c) => c.cell.held)
    .filter((h) => h.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED)
    .map((h) => h.offering);
  return [...new Set(list)];
}

/** The enrolments that are not settled: they wait for a decision, a place or the draw (*Noch offen*). */
export function openItems(
  model: PlanModel,
): { offering: Offering; enrolment: Enrolment; state: Exclude<WeekState, undefined> }[] {
  return model.plan.enrolments.flatMap((enrolment) => {
    const offering = model.grid.offerings.find((o) => o.id === enrolment.offeringId);
    const state = weekState(enrolment);
    return offering && state && state !== 'trial' ? [{ offering, enrolment, state }] : [];
  });
}
