import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { Epoch, EpochDates, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import type { I18nKey } from '../../../core/i18n/i18n';
import { numericDate, parseDate } from '../../../core/people/labels';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';

/** An epoch's dates as the form edits them: days as typed (dd.MM.yyyy), the closing time as HH:MM. */
export interface EpochDraft {
  start: string;
  end: string;
  enFrom: string;
  enTo: string;
  enTime: string;
  clFrom: string;
  clTo: string;
}

/** The time a new epoch's enrolment window closes. */
export const DEFAULT_CLOSES_AT = '18:00';

export function emptyDraft(): EpochDraft {
  return { start: '', end: '', enFrom: '', enTo: '', enTime: DEFAULT_CLOSES_AT, clFrom: '', clTo: '' };
}

/** The form of a saved epoch. */
export function draftOf(e: Epoch): EpochDraft {
  const d = e.dates;
  return {
    start: numericDate(d?.firstDay),
    end: numericDate(d?.lastDay),
    enFrom: numericDate(d?.enrolmentFirstDay),
    enTo: numericDate(d?.enrolmentLastDay),
    enTime: d?.enrolmentClosesAt ?? DEFAULT_CLOSES_AT,
    clFrom: numericDate(d?.closingFirstDay),
    clTo: numericDate(d?.closingLastDay),
  };
}

const order = (d: LocalDate) => d.year * 10_000 + d.month * 100 + d.day;
const pad = (n: number) => String(n).padStart(2, '0');

/** "05.–09.10.2026" within a month, "28.09.–09.10.2026" within a year, "21.12.2026–01.01.2027" across. */
export function rangeText(a: LocalDate | undefined, b: LocalDate | undefined): string {
  if (!a || !b) return '';
  const start =
    a.year === b.year && a.month === b.month
      ? `${pad(a.day)}.`
      : a.year === b.year
        ? `${pad(a.day)}.${pad(a.month)}.`
        : numericDate(a);
  return `${start}–${numericDate(b)}`;
}

/** True when the epoch's days leave the school year's days: its dates or the year's were changed after it was saved. */
export function outsideYear(e: Epoch, first: LocalDate | undefined, last: LocalDate | undefined): boolean {
  const a = e.dates?.firstDay;
  const b = e.dates?.lastDay;
  if (!a || !b || !first || !last) return false;
  return order(a) < order(first) || order(b) > order(last);
}

/** True when the window of an epoch of the next school year opens on or before the last day of the year that holds today. */
export function windowTooEarly(e: Epoch, currentLast: LocalDate | undefined): boolean {
  const from = e.dates?.enrolmentFirstDay;
  return !!from && !!currentLast && order(from) <= order(currentLast);
}

/** "01.03." of a day. */
export function dayMonth(d: LocalDate | undefined): string {
  return d ? `${pad(d.day)}.${pad(d.month)}.` : '';
}

/** The epoch the page opens on: the next one that has not begun, else the running one, else the last. */
export function epochToPrepare(epochs: readonly Epoch[]): Epoch | undefined {
  const ahead = [EpochState.EPOCH_STATE_PLANNED, EpochState.EPOCH_STATE_ENROLMENT_OPEN];
  return (
    epochs.find((e) => ahead.includes(e.state)) ??
    epochs.find((e) => e.state === EpochState.EPOCH_STATE_RUNNING) ??
    epochs.at(-1)
  );
}

/** Another epoch the dates meet and the days both would run. */
export interface DraftOverlap {
  number: number;
  range: string;
  from: LocalDate;
  to: LocalDate;
}

/** What the form says about a draft before it is saved. */
export interface DraftCheck {
  /** The end lies before the start. */
  errEnd: boolean;
  /** The closing week is not inside the epoch (or ends before it begins). */
  errClosing: boolean;
  /** The enrolment window closes before it opens. */
  errEnrol: boolean;
  /** A day or the time is missing or impossible. */
  missing: boolean;
  overlap: DraftOverlap | null;
  /** The dates to send, when nothing above stops it (an overlap is refused on its own). */
  dates: EpochDates | null;
}

const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;

/** Checks a draft against itself and the other epochs of the year (self: the epoch being edited). */
export function checkDraft(draft: EpochDraft, epochs: readonly Epoch[], self: string): DraftCheck {
  const [start, end, enFrom, enTo, clFrom, clTo] = [
    draft.start,
    draft.end,
    draft.enFrom,
    draft.enTo,
    draft.clFrom,
    draft.clTo,
  ].map((t) => parseDate(t));
  const errEnd = !!start && !!end && order(end) < order(start);
  const errClosing =
    !errEnd &&
    !!start &&
    !!end &&
    !!clFrom &&
    !!clTo &&
    (order(clFrom) < order(start) || order(clTo) > order(end) || order(clTo) < order(clFrom));
  const errEnrol =
    !!enFrom && !!enTo && (order(enTo) < order(enFrom) || (order(enTo) === order(enFrom) && draft.enTime === '00:00'));
  const missing = !start || !end || !enFrom || !enTo || !clFrom || !clTo || !TIME.test(draft.enTime);
  let overlap: DraftOverlap | null = null;
  if (start && end && !errEnd) {
    for (const o of epochs) {
      const of = o.dates?.firstDay;
      const ol = o.dates?.lastDay;
      if (o.id === self || !of || !ol || order(start) > order(ol) || order(end) < order(of)) continue;
      overlap = {
        number: o.number,
        range: rangeText(of, ol),
        from: order(start) > order(of) ? start : of,
        to: order(end) < order(ol) ? end : ol,
      };
      break;
    }
  }
  const dates =
    missing || errEnd || errClosing || errEnrol
      ? null
      : {
          firstDay: start,
          lastDay: end,
          enrolmentFirstDay: enFrom,
          enrolmentLastDay: enTo,
          enrolmentClosesAt: draft.enTime,
          closingFirstDay: clFrom,
          closingLastDay: clTo,
        };
  return { errEnd, errClosing, errEnrol, missing, overlap, dates };
}

/** How a state shows: its word, the chip's tone and its icon. */
export interface StateLook {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

export const STATE_LOOK: Readonly<Record<EpochState, StateLook>> = {
  [EpochState.EPOCH_STATE_UNSPECIFIED]: { key: 'epochs.state.planned', tone: 'neutral', icon: 'calendar' },
  [EpochState.EPOCH_STATE_PLANNED]: { key: 'epochs.state.planned', tone: 'neutral', icon: 'calendar' },
  [EpochState.EPOCH_STATE_ENROLMENT_OPEN]: { key: 'epochs.state.open', tone: 'primary', icon: 'clock' },
  [EpochState.EPOCH_STATE_RUNNING]: { key: 'epochs.state.running', tone: 'ok', icon: 'play' },
  [EpochState.EPOCH_STATE_DONE]: { key: 'epochs.state.done', tone: 'neutral', icon: 'check' },
  [EpochState.UNRECOGNIZED]: { key: 'epochs.state.planned', tone: 'neutral', icon: 'calendar' },
};
