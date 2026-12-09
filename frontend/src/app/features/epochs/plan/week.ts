import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Enrolment, EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18nKey } from '../../../core/i18n/i18n';
import { Cell, PlanModel } from './plan';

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

/** A window of a weekday with what the plan holds in it; a window an earlier module covers is left out. */
export interface WeekCell {
  cell: Cell;
  /** How many windows the module spans (1 or 2). */
  span: number;
  state: WeekState;
}

/** The cells of a weekday: the windows with their module, the fixed blocks and the free windows. */
export function weekCells(model: PlanModel, weekday: number): WeekCell[] {
  return model
    .cells(weekday)
    .filter((c) => !c.covered)
    .map((cell) => ({
      cell,
      span: cell.chosen?.fields ? Math.max(1, cell.chosen.fields.lastWindow - cell.chosen.fields.firstWindow + 1) : 1,
      state: weekState(cell.enrolment),
    }));
}

/** The confirmed modules of a weekday in the order of their start: *Als Nächstes*. */
export function dayModules(model: PlanModel, weekday: number): Offering[] {
  return weekCells(model, weekday)
    .filter((c) => c.cell.chosen && c.cell.enrolment?.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED)
    .map((c) => c.cell.chosen!);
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
