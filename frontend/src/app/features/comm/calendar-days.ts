import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { CalendarEntry } from '../../../gen/schulkern/comm/v1/calendar';

/** Arithmetic with calendar days, which have no time and no zone. */
const DAY = 86_400_000;

export const toNumber = (d: LocalDate) => Date.UTC(d.year, d.month - 1, d.day) / DAY;

export function fromNumber(n: number): LocalDate {
  const d = new Date(n * DAY);
  return { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate() };
}

export const plus = (d: LocalDate, days: number) => fromNumber(toNumber(d) + days);

/** Monday of the week a day lies in (1970-01-01 was a Thursday). */
export const monday = (d: LocalDate) => fromNumber(toNumber(d) - ((((toNumber(d) + 3) % 7) + 7) % 7));

/** The first day of the month so many months away. */
export const month = (d: LocalDate, away: number) => fromNumber(Date.UTC(d.year, d.month - 1 + away, 1) / DAY);

export const same = (a: LocalDate, b: LocalDate) => toNumber(a) === toNumber(b);

export type Mode = 'agenda' | 'week' | 'month';

/** How many days the agenda shows more at a time, and at most. */
export const AGENDA_DAYS = 28;
export const MOST_DAYS = 56;

/** The days a view shows: the agenda from a day on, the week from its Monday, the month with the days of its first and last week. */
export function rangeOf(mode: Mode, anchor: LocalDate, agendaDays: number): { from: LocalDate; until: LocalDate } {
  if (mode === 'agenda') return { from: anchor, until: plus(anchor, agendaDays - 1) };
  if (mode === 'week') return { from: monday(anchor), until: plus(monday(anchor), 6) };
  return { from: monday(month(anchor, 0)), until: plus(monday(plus(month(anchor, 1), -1)), 6) };
}

/** A day with what is on it. */
export interface CalendarDay {
  day: LocalDate;
  entries: readonly CalendarEntry[];
}

/** The days of a range, each with its entries: those of the whole day first. */
export function daysOf(from: LocalDate, until: LocalDate, entries: readonly CalendarEntry[]): CalendarDay[] {
  const out: CalendarDay[] = [];
  for (let n = toNumber(from); n <= toNumber(until); n++) {
    const on = entries.filter((e) => toNumber(e.firstDay!) <= n && n <= toNumber(e.lastDay!));
    out.push({ day: fromNumber(n), entries: [...on.filter((e) => !e.startsAt), ...on.filter((e) => e.startsAt)] });
  }
  return out;
}
