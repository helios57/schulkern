import {
  GridWindow,
  Enrolment,
  EnrolmentStatus,
  GetWeekGridResponse,
  Plan,
  PlanState,
  RestoreObstacle,
  RestoredModule,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';

/** One time window of the planner's grid: what can be picked in it and what is. */
export interface Cell {
  window: GridWindow;
  /** An extra window of this student's week (REQ-CUST-ACAD-064): not of her grid, only for what overlaps none of its windows. */
  extra: boolean;
  /** The offerings that start in this window (a two-window offering is listed in its first). */
  options: readonly Offering[];
  /** The offering the plan holds here, also when it starts in an earlier window. */
  chosen: Offering | undefined;
  enrolment: Enrolment | undefined;
  /** Every choice of the plan that holds this window: more than one is a double booking (UJ-15.E14). */
  held: readonly { offering: Offering; enrolment: Enrolment }[];
  /** Waitlisted enrolments of a window another choice holds: the student waits there and sits in the other (UJ-02.S16). */
  waiting: readonly { offering: Offering; enrolment: Enrolment }[];
  /** The approved self modules that hold this window (slice 2D.1; UJ-15.S21): they clash with a pick like any choice. */
  selfs: readonly SelfModule[];
  /** The choice started in an earlier window and covers this one. */
  covered: boolean;
}

/** The mark of a trial enrolment (*Schnuppern*, slice 2B.8): waiting for a decision, or accepted. */
export function trialChip(
  en: Enrolment | undefined,
): { key: 'plan.trial' | 'plan.trial.waiting'; tone: 'ok' | 'warn' } | undefined {
  if (!en?.trial) return undefined;
  return en.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING
    ? { key: 'plan.trial.waiting', tone: 'warn' }
    : { key: 'plan.trial', tone: 'ok' };
}

/** An offering with its own start and end time instead of windows (slice 2A.12). */
export function isOwnTime(o: Offering): boolean {
  return !!o.fields?.ownStart;
}

/** Real times overlap when each starts before the other ends; touching ends do not (DATA-MODEL §4). */
export function overlaps(o: Offering, w: GridWindow): boolean {
  return o.startsAt < w.endsAt && w.startsAt < o.endsAt;
}

/** An extra window holds something of the plan or an appointment: only the planner also shows one to choose in. */
export function holds(c: Pick<Cell, 'held' | 'waiting' | 'selfs'>): boolean {
  return c.held.length > 0 || c.waiting.length > 0 || c.selfs.length > 0;
}

/**
 * What a choice, or a self module, of a cell clashes with there. A window of the grid holds one choice, so it is everything else in
 * it; an extra window may span several times that follow each other, so there only an overlap of the real times counts
 * (REQ-CUST-ACAD-064).
 */
export function rivals(
  cell: Pick<Cell, 'extra' | 'held' | 'selfs'>,
  of: { id: string; startsAt: string; endsAt: string },
): Pick<Cell, 'held' | 'selfs'> {
  const meets = (x: { id: string; startsAt: string; endsAt: string }) =>
    x.id !== of.id && (!cell.extra || (x.startsAt < of.endsAt && of.startsAt < x.endsAt));
  return { held: cell.held.filter((h) => meets(h.offering)), selfs: cell.selfs.filter(meets) };
}

/** What a pick does to the choices of the plan at its time. */
export interface Swap {
  /** The choice of the window that the pick replaces. */
  replaces: Held | undefined;
  /** Every choice that leaves the plan: the replaced one and, for a pick over two windows, one that stood alone in the second. */
  goes: readonly Held[];
  /** The choices and self modules that stay and clash with the pick: it waits for a decision beside them. */
  held: readonly Held[];
  selfs: readonly SelfModule[];
  /** A module for the whole year is among them (the pick or a choice): it is never replaced and replaces nothing. */
  series: boolean;
}

type Held = Cell['held'][number];

/**
 * What picking an offering in a cell does (REQ-CUST-ACAD-008, REQ-CUST-ACAD-064; the rule of the server's Enrol), so the page says it
 * before the tap counts: one choice of the window is replaced, more than one or a self module clash; a pick over two windows takes a
 * choice that stands alone in the second with it. A whole-year series replaces nothing and is never replaced, and after the window
 * (`closed`) only a choice that waits for a decision goes.
 */
export function swapOf(day: readonly Cell[], cell: Cell, o: Offering, closed: boolean): Swap {
  const whole = (h: Held) => !!h.offering.series?.wholeYear;
  const may = (h: Held) =>
    !o.series?.wholeYear && !whole(h) && (!closed || h.enrolment.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING);
  const here = rivals(cell, o);
  const only = here.held.length === 1 && here.selfs.length === 0 ? here.held[0] : undefined;
  const replaces = only && may(only) ? only : undefined;
  const at = o.fields;
  const along = (h: Held) => {
    const f = h.offering.fields;
    return (
      !closed &&
      may(h) &&
      !!at &&
      !!f &&
      f.gridId === at.gridId &&
      at.lastWindow > at.firstWindow &&
      f.firstWindow > at.firstWindow &&
      f.lastWindow <= at.lastWindow
    );
  };
  const meets = (x: { startsAt: string; endsAt: string }) => x.startsAt < o.endsAt && o.startsAt < x.endsAt;
  const others = new Map<string, Held>();
  const selfs = new Map<string, SelfModule>(here.selfs.map((m) => [m.id, m]));
  for (const h of here.held) others.set(h.enrolment.id, h);
  for (const c of day) {
    for (const h of [...c.held, ...c.waiting]) if (meets(h.offering)) others.set(h.enrolment.id, h);
    for (const m of c.selfs) if (meets(m)) selfs.set(m.id, m);
  }
  const rest = [...others.values()].filter(
    (h) => h.offering.id !== o.id && h !== replaces && h.enrolment.id !== replaces?.enrolment.id,
  );
  const taken = rest.filter(along);
  // A place on the waitlist holds no window, so nothing clashes with it.
  const held = rest.filter(
    (h) => !taken.includes(h) && h.enrolment.status !== EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED,
  );
  return {
    replaces,
    goes: [...(replaces ? [replaces] : []), ...taken],
    held,
    selfs: [...selfs.values()],
    series: held.some(whole) || (!!o.series?.wholeYear && held.length + selfs.size > 0),
  };
}

/** One card of a window: a module, a self module or a coaching appointment. */
export interface WindowCard<M> {
  key: string;
  startsAt: string;
  module?: M;
  self?: SelfModule;
  talk?: CoachingAppointment;
}

/** The cards of an extra window in the order of the day, whatever their kind and whenever they were picked; else as given. */
export function inOrder<C extends { startsAt: string }>(extra: boolean, cards: readonly C[]): C[] {
  return extra ? [...cards].sort((a, b) => a.startsAt.localeCompare(b.startsAt)) : [...cards];
}

/** "12:00–13:15" when the module does not fill the window it stands in; "" when the window's time says it already. */
export function ownTimes(o: Offering, w: GridWindow): string {
  return o.startsAt && (o.startsAt !== w.startsAt || o.endsAt !== w.endsAt) ? `${o.startsAt}–${o.endsAt}` : '';
}

/** The lines of the drawn week from the top: the CSS grid row of a window, without a gap for an extra window that is not shown. */
export function gridLines(windows: readonly GridWindow[]): (w: GridWindow) => number {
  const rows = [...new Set(windows.map((w) => w.row))].sort((a, b) => a - b);
  // Line 1 holds the names of the weekdays.
  return (w) => rows.indexOf(w.row) + 2;
}

/** The weekdays 1 (Monday) to 5 (Friday). */
export const WEEKDAYS: readonly number[] = [1, 2, 3, 4, 5];

/**
 * The planner's model (slice 2B.1, board Planner): the week grid and the plan of a student, and what
 * the screen derives from them: the cells per weekday, how many windows of a day are chosen and the
 * figures of the meter. The pages hold it in a signal and replace it with the answer of each call.
 */
export class PlanModel {
  private readonly byId = new Map<string, Offering>();

  constructor(
    readonly grid: GetWeekGridResponse,
    readonly plan: Plan,
  ) {
    for (const o of grid.offerings) this.byId.set(o.id, o);
  }

  /** The windows of a weekday in the order of the day, fixed blocks and her extra windows included, with their options and choice. */
  cells(weekday: number): Cell[] {
    const active = this.plan.enrolments
      .filter((e) => e.status !== EnrolmentStatus.ENROLMENT_STATUS_CANCELLED)
      .flatMap((e) => {
        const offering = this.byId.get(e.offeringId);
        return offering ? [{ enrolment: e, offering }] : [];
      });
    const extras = new Set(this.grid.extraWindows);
    return [...this.grid.windows, ...this.grid.extraWindows]
      .filter((w) => w.weekday === weekday)
      .sort((a, b) => a.row - b.row)
      .map((window) => {
        // An own time sits in every window of its weekday that its real times overlap (ADR-27).
        const here = active.filter((a) =>
          isOwnTime(a.offering)
            ? a.offering.fields?.weekday === weekday && !window.fixed && overlaps(a.offering, window)
            : a.offering.fields?.weekday === weekday &&
              (a.offering.fields?.firstWindow ?? 0) <= window.position &&
              window.position <= (a.offering.fields?.lastWindow ?? 0),
        );
        // A waitlisted place is no choice of the window while another enrolment holds it.
        const placed = here.filter((a) => a.enrolment.status !== EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED);
        const extra = extras.has(window);
        const waiting = here.filter(
          (a) => !placed.includes(a) && rivals({ extra, held: placed, selfs: [] }, a.offering).held.length > 0,
        );
        const held = inOrder(
          extra,
          here.filter((a) => !waiting.includes(a)).map((a) => ({ ...a, startsAt: a.offering.startsAt })),
        );
        return {
          window,
          extra,
          options: inOrder(
            extra,
            this.grid.offerings.filter((o) =>
              isOwnTime(o)
                ? o.fields?.weekday === weekday && !window.fixed && overlaps(o, window)
                : o.fields?.weekday === weekday && o.fields.firstWindow === window.position,
            ),
          ),
          chosen: held[0]?.offering,
          enrolment: held[0]?.enrolment,
          held,
          waiting,
          // A self module sits by its real times too: its window may be one of her former grid.
          selfs: this.selfModules.filter(
            (m) =>
              m.fields?.weekday === weekday &&
              !window.fixed &&
              m.startsAt < window.endsAt &&
              window.startsAt < m.endsAt,
          ),
          covered:
            held.length > 0 &&
            held.every((h) => !isOwnTime(h.offering) && (h.offering.fields?.firstWindow ?? 0) < window.position),
        };
      });
  }

  /** The self modules that count: the approved ones (slice 2D.1). */
  get selfModules(): SelfModule[] {
    return this.plan.selfModules.filter((m) => m.state === SelfModuleState.SELF_MODULE_STATE_APPROVED);
  }

  /** The approved self modules without a window (*Ohne feste Zeit*). */
  get selfNoFixed(): SelfModule[] {
    return this.selfModules.filter((m) => !m.fields?.weekday);
  }

  /** The self modules the cells do not show: the approved ones without a window, then those that do not count yet. */
  get selfOutside(): SelfModule[] {
    return [...this.selfNoFixed, ...this.selfPending];
  }

  /** The self modules that do not count yet: proposed, or sent back for a revision. */
  get selfPending(): SelfModule[] {
    return this.plan.selfModules.filter((m) => m.state !== SelfModuleState.SELF_MODULE_STATE_APPROVED);
  }

  /** The choices of the plan without a fixed time (*Ohne feste Zeit*). */
  get noFixedTime(): { offering: Offering; enrolment: Enrolment }[] {
    return this.plan.enrolments.flatMap((e) => {
      const offering = this.byId.get(e.offeringId);
      return offering && offering.fields?.weekday === 0 ? [{ offering, enrolment: e }] : [];
    });
  }

  /** "4/5": the windows of the day that hold a choice, of all module windows of her grid (an extra window is none). */
  progress(weekday: number): string {
    const cells = this.cells(weekday).filter((c) => !c.window.fixed && !c.extra);
    return `${cells.filter((c) => c.chosen).length}/${cells.length}`;
  }

  /** The modules of the plan that count, as the server counts them (not a trial, not *Lernzeit*; an approved self module is one). */
  get modules(): number {
    return this.plan.moduleCount;
  }

  /** Places asked for in limited offerings, which wait for the draw. */
  get requested(): number {
    return this.plan.enrolments.filter((e) => e.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED).length;
  }

  /** The WS of the enrolments that wait for a decision, in tenths; a trial never counts (slice 2C.1, UJ-15.S12). */
  get pendingTenths(): number {
    return this.plan.enrolments
      .filter((e) => e.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING && !e.trial)
      .map((e) => this.byId.get(e.offeringId))
      .reduce((sum, o) => sum + (o && !o.excludedFromEvaluation ? o.workloadTenths : 0), 0);
  }

  /** The WS still missing to the lowest value of the band, in tenths; 0 once it is reached. */
  get missingTenths(): number {
    return Math.max(0, this.plan.targetMinTenths - this.plan.totalTenths);
  }

  /** The meter's fill, 0–100: the total against the top of the band. */
  get percent(): number {
    return this.plan.targetMaxTenths > 0
      ? Math.min(100, Math.round((100 * this.plan.totalTenths) / this.plan.targetMaxTenths))
      : 0;
  }
}

/** Tenths of a WS as written: "19", "19,5" ("19.5" in English). */
export function tenths(value: number, decimal: string): string {
  const text = String(value / 10);
  return decimal === '.' ? text : text.replace('.', decimal);
}

/** The weekday index 1 (Monday) … 5 of a calendar day, 0 for a weekend. */
export function weekdayOf(year: number, month: number, day: number): number {
  const d = new Date(Date.UTC(year, month - 1, day)).getUTCDay();
  return d >= 1 && d <= 5 ? d : 0;
}

/**
 * The plan is binding for the caller (slice 2D.6; UJ-15.S37): the coach confirmed it, and the student and her
 * guardians no longer change it. Staff acting for the student (`behalf`) still do, and the plan stays confirmed.
 */
export function bound(plan: Plan | undefined, behalf: string): boolean {
  return plan?.state === PlanState.PLAN_STATE_CONFIRMED && !behalf;
}

/** A guardian changes the plan of a child without a login only with more than information rights; the student always does. */
export function mayChange(child: { infoOnly: boolean; hasLogin: boolean } | undefined): boolean {
  return !child || (!child.infoOnly && !child.hasLogin);
}

/** The epoch takes enrolments now: its window is open, or the date of the year planning opened it before (slice 2D.21). */
export function takesEnrolments(epoch: Pick<Epoch, 'state' | 'yearPlanningOpen'> | undefined): boolean {
  return epoch?.state === EpochState.EPOCH_STATE_ENROLMENT_OPEN || !!epoch?.yearPlanningOpen;
}

/** The window of the epoch has not opened and the year planning has not either: the epoch waits for its first day. */
export function waitsToOpen(epoch: Epoch | undefined): boolean {
  return !!epoch && epoch.state === EpochState.EPOCH_STATE_PLANNED && !epoch.enrolmentClosed && !takesEnrolments(epoch);
}

/** What the epoch choice says of an epoch: *Einschreibung offen*, *Fenster geschlossen* or *Einschreibung ab 17.08.2026*. */
export interface EpochTag {
  key: 'plan.epochs.open' | 'plan.epochs.closed' | 'plan.epochs.from';
  params: Record<string, string>;
  tone: 'ok' | 'neutral' | 'warn';
}

/** "17.08.2026". */
const day = (d: { year: number; month: number; day: number } | undefined): string =>
  d ? `${String(d.day).padStart(2, '0')}.${String(d.month).padStart(2, '0')}.${d.year}` : '';

/** The tag of an epoch in the epoch choice (slice 2D.21; UJ-15.S40, E29). */
export function epochTag(e: Epoch): EpochTag {
  if (takesEnrolments(e)) return { key: 'plan.epochs.open', params: {}, tone: 'ok' };
  if (waitsToOpen(e))
    return {
      key: 'plan.epochs.from',
      params: { date: day(e.enrolmentFrom ?? e.dates?.enrolmentFirstDay) },
      tone: 'neutral',
    };
  return { key: 'plan.epochs.closed', params: {}, tone: 'warn' };
}

/** The epochs the choice offers: those that have not ended. */
export function choosable(epochs: readonly Epoch[]): readonly Epoch[] {
  return epochs.filter((e) => e.state !== EpochState.EPOCH_STATE_DONE);
}

/** The epoch is over: nothing of its plan changes any more, so a confirmed plan needs no way forward. */
export function epochOver(epoch: { state: EpochState } | undefined): boolean {
  return epoch?.state === EpochState.EPOCH_STATE_DONE;
}

/** The way forward on a confirmed plan: ask the coach; a guardian's text names the child. */
export function confirmedHint(i18n: I18n, child: { firstName: string } | undefined): string {
  return child ? i18n.t('plan.confirmed.hint.guardian', { name: child.firstName }) : i18n.t('plan.confirmed.hint');
}

/** The server refused a change because the coach confirmed the plan meanwhile (FAILED_PRECONDITION `plan_confirmed`). */
export function planConfirmed(error: unknown): boolean {
  return (
    error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION && error.message === 'plan_confirmed'
  );
}

/**
 * A removal or a swap that the toast offers to undo (REQ-CUST-ACAD-008). The server keeps what it took, for the student it was taken from,
 * also when a guardian looks at another child meanwhile.
 */
export interface Undo {
  student: string;
  /** The ID the server gave the removal; "" once it is undone. */
  removal: string;
  /** What the toast says went. */
  titles: readonly string[];
  /** After the undo: what did not come back as it was, a sentence each. The toast then offers nothing any more. */
  told?: readonly string[];
}

/** The undo of a removal or a swap; none when nothing was taken out. */
export function undoOf(student: string, removal: string, titles: readonly string[]): Undo | undefined {
  return removal ? { student, removal, titles } : undefined;
}

/** Every difference an undo left, a sentence each: what stayed out and why, and what is back but not as it was. Empty when all is as before. */
export function toldOf(i18n: I18n, modules: readonly RestoredModule[]): string[] {
  return modules.flatMap((m) => {
    const say = (key: I18nKey, params: Record<string, string | number> = {}) =>
      i18n.t(key, { title: m.title, ...params });
    if (!m.back) {
      switch (m.missing) {
        case RestoreObstacle.RESTORE_OBSTACLE_EXPIRED:
          return [say('plan.undo.expired')];
        case RestoreObstacle.RESTORE_OBSTACLE_CHANGED:
          return [say('plan.undo.touched')];
        default:
          return [say('plan.undo.gone')];
      }
    }
    const lines: string[] = [];
    const why = [
      ...(m.newWarnings.includes('CLASH') ? [i18n.t('plan.undo.why.clash')] : []),
      ...(m.newWarnings.some((w) => w.startsWith('RULE_')) ? [i18n.t('plan.undo.why.rule')] : []),
    ].join(', ');
    const moved = m.status !== m.oldStatus;
    if (m.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING) {
      if (why) lines.push(say('plan.undo.pending.why', { why }));
      else if (moved) lines.push(say('plan.undo.pending'));
    } else if (m.status === EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED) {
      if (moved) lines.push(say('plan.undo.waitlisted', { n: m.position }));
      else if (m.position !== m.oldPosition)
        lines.push(say('plan.undo.position', { old: m.oldPosition, n: m.position }));
    } else if (moved) {
      const asked = m.status === EnrolmentStatus.ENROLMENT_STATUS_REQUESTED;
      lines.push(say(asked ? 'plan.undo.requested' : 'plan.undo.confirmed'));
    }
    if (why && m.status !== EnrolmentStatus.ENROLMENT_STATUS_PENDING)
      lines.push(say(m.trial ? 'plan.undo.trial' : m.accepted ? 'plan.undo.covered' : 'plan.undo.beside', { why }));
    if (m.alternativeReturned) lines.push(say('plan.undo.returned', { alternative: m.alternativeReturned }));
    if (m.timeChanged) lines.push(say('plan.undo.time'));
    if (m.roomChanged) lines.push(say('plan.undo.room'));
    if (m.alternativeGone) lines.push(say('plan.undo.alternative'));
    return lines;
  });
}

/** The server knows no such removal any more (NOT_FOUND `removal`): it was undone already, or its 24 hours are over. */
export function removalOver(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND && error.message === 'removal';
}

/** The module title with its group: "Geografie: Alpen · G2". */
export function offeringTitle(o: Offering): string {
  return o.fields?.groupLabel ? `${o.moduleTitle} · ${o.fields.groupLabel}` : o.moduleTitle;
}

/** "Lukas Meier: «nächstes Jahr»": who rejected the enrolment and why (slice 2C.2). */
export function rejectedBy(i18n: I18n, en: Enrolment): string {
  return i18n.t('plan.rejected.by', { name: en.decidedByName, comment: en.decisionComment });
}
