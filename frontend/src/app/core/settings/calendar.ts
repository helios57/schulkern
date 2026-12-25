import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { Holiday, SchoolCalendar } from '../../../gen/schulkern/core/v1/settings';
import type { I18nKey } from '../i18n/i18n';
import { numericDate, parseDate } from '../people/labels';

/** A holiday as the form edits it: the dates as typed (dd.MM.yyyy). */
export interface HolidayDraft {
  /** Stable within one form: the ids of the fields. */
  id: number;
  name: string;
  from: string;
  to: string;
}

/** The calendar as the form edits it. */
export interface CalendarDraft {
  /** The academic year being edited; "" creates the year (none holds today or lies ahead). */
  yearId: string;
  from: string;
  to: string;
  holidays: HolidayDraft[];
}

/** What needs a correction before saving, per field. */
export interface CalendarErrors {
  from?: I18nKey;
  to?: I18nKey;
  holidays: Record<number, { from?: I18nKey; to?: I18nKey }>;
}

const sameDay = (a: LocalDate, b: LocalDate) => a.year === b.year && a.month === b.month && a.day === b.day;
const order = (d: LocalDate) => d.year * 10_000 + d.month * 100 + d.day;

/** "17.11.2026" for a single day, "12.10.–23.10.2026" within a year, "21.12.2026–01.01.2027" across. */
export function holidayDates(h: Holiday): string {
  const first = h.firstDay;
  const last = h.lastDay ?? first;
  if (!first) return '';
  if (!last || sameDay(first, last)) return numericDate(first);
  const start = first.year === last.year ? numericDate(first).slice(0, 6) : numericDate(first);
  return `${start}–${numericDate(last)}`;
}

/** "2026/27" of the school year; "" without one. */
export function yearLabel(c: SchoolCalendar | undefined): string {
  if (!c?.firstDay || !c.lastDay) return '';
  return `${c.firstDay.year}/${String(c.lastDay.year % 100).padStart(2, '0')}`;
}

/** "17.08.2026–02.07.2027"; "" without a year. */
export function yearDates(c: SchoolCalendar | undefined): string {
  if (!c?.firstDay || !c.lastDay) return '';
  return `${numericDate(c.firstDay)}–${numericDate(c.lastDay)}`;
}

/** The form of the saved calendar. */
export function draftOf(c: SchoolCalendar | undefined): CalendarDraft {
  return {
    yearId: c?.yearId ?? '',
    from: numericDate(c?.firstDay),
    to: numericDate(c?.lastDay),
    holidays: (c?.holidays ?? []).map((h, i) => ({
      id: i + 1,
      name: h.name,
      from: numericDate(h.firstDay),
      to: h.lastDay && h.firstDay && !sameDay(h.firstDay, h.lastDay) ? numericDate(h.lastDay) : '',
    })),
  };
}

/**
 * Checks the form and returns what the server is asked to save: the year, and the entries that have
 * a name and a first day, a single day where "Bis" is empty, sorted by date. A typed date that is no
 * calendar day is an error at its field; an entry without a name or a date is left out, as the help
 * text says.
 */
export function checkCalendar(draft: CalendarDraft): { errors: CalendarErrors; calendar?: SchoolCalendar } {
  const errors: CalendarErrors = { holidays: {} };
  const firstDay = parseDate(draft.from);
  const lastDay = parseDate(draft.to);
  if (!firstDay) errors.from = 'settings.error.date';
  if (!lastDay) errors.to = 'settings.error.date';
  else if (firstDay && order(lastDay) <= order(firstDay)) errors.to = 'settings.error.yearOrder';
  const holidays: Holiday[] = [];
  for (const h of draft.holidays) {
    const from = h.from.trim() ? parseDate(h.from) : undefined;
    const to = h.to.trim() ? parseDate(h.to) : undefined;
    const bad: { from?: I18nKey; to?: I18nKey } = {};
    if (h.from.trim() && !from) bad.from = 'settings.error.date';
    if (h.to.trim() && !to) bad.to = 'settings.error.date';
    if (bad.from || bad.to) {
      errors.holidays[h.id] = bad;
      continue;
    }
    if (!h.name.trim() || !from) continue;
    holidays.push({ name: h.name.trim(), firstDay: from, lastDay: to && order(to) >= order(from) ? to : from });
  }
  if (errors.from || errors.to || Object.keys(errors.holidays).length > 0) return { errors };
  holidays.sort((a, b) => order(a.firstDay!) - order(b.firstDay!) || order(a.lastDay!) - order(b.lastDay!));
  // Whether the year is released is the server's answer; what a save sends there does not count.
  return { errors, calendar: { yearId: draft.yearId, firstDay, lastDay, holidays, released: false } };
}
