import { Absence, AbsenceDays, AbsenceHalf } from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';
import { dayNumber } from './absence-text';

/** How long the child stays away, as the board asks: a half of one day, the whole day, or several days. */
export type Span = 'am' | 'pm' | 'day' | 'range';

export const SPANS: readonly { id: Span; key: I18nKey }[] = [
  { id: 'am', key: 'absences.half.am' },
  { id: 'pm', key: 'absences.half.pm' },
  { id: 'day', key: 'absences.half.day' },
  { id: 'range', key: 'absences.half.range' },
];

/** The open report, as typed. */
export interface ReportDraft {
  studentId: string;
  span: Span;
  first: string;
  last: string;
  categoryId: string;
  note: string;
}

/** A new report for one day: the child's next school day. */
export function reportDraft(studentId: string, categoryId: string, next: LocalDate): ReportDraft {
  const day = numericDate(next);
  return { studentId, span: 'day', first: day, last: day, categoryId, note: '' };
}

const HALF: Readonly<Record<Span, AbsenceHalf>> = {
  am: AbsenceHalf.ABSENCE_HALF_MORNING,
  pm: AbsenceHalf.ABSENCE_HALF_AFTERNOON,
  day: AbsenceHalf.ABSENCE_HALF_DAY,
  range: AbsenceHalf.ABSENCE_HALF_DAY,
};

export interface DayErrors {
  first?: I18nKey;
  last?: I18nKey;
}

/** The days of the report, or what is wrong with them. */
export function reportDays(d: Pick<ReportDraft, 'span' | 'first' | 'last'>): { days?: AbsenceDays; errors: DayErrors } {
  const errors: DayErrors = {};
  const firstDay = parseDate(d.first);
  const lastDay = d.span === 'range' ? parseDate(d.last) : firstDay;
  if (!firstDay) errors.first = 'absences.error.day';
  if (!lastDay && d.span === 'range') errors.last = 'absences.error.day';
  if (firstDay && lastDay) {
    const length = dayNumber(lastDay) - dayNumber(firstDay);
    if (length < 0) errors.last = 'absences.error.order';
    else if (length > 366) errors.last = 'absences.error.long';
  }
  const ok = firstDay && lastDay && !errors.first && !errors.last;
  return ok ? { days: { firstDay, lastDay, half: HALF[d.span] }, errors } : { errors };
}

/** What becomes of an absence: withdrawn, shortened, or with another reason or note. */
export type ChangeKind = 'withdraw' | 'back' | 'why';

export interface ChangeDraft {
  /** Nothing is chosen until somebody chooses. */
  kind: ChangeKind | '';
  /** The first day on which the child is back. */
  day: string;
  /** Back only for the afternoon of that day. */
  afternoon: boolean;
  categoryId: string;
  note: string;
  /** The office's reason for days that are over. */
  reason: string;
}

/** Whether there is anything between all of it and none of it: a half-day of one day cannot get shorter. */
export function canShorten(a: Absence): boolean {
  return a.half === AbsenceHalf.ABSENCE_HALF_DAY || dayNumber(a.firstDay!) < dayNumber(a.lastDay!);
}

/** What a change opens with: nothing chosen and no day, so a change is never saved that nobody meant. */
export function changeDraft(a: Absence): ChangeDraft {
  return { kind: '', day: '', afternoon: false, categoryId: a.category?.id ?? '', note: a.note, reason: '' };
}

/** When the child is back, or what is wrong with it: one of several days, or the afternoon of the only one. */
export function backDay(a: Absence, d: ChangeDraft): { day?: LocalDate; afternoon: boolean; error?: I18nKey } {
  if (!severalDays(a)) return { day: a.firstDay, afternoon: true };
  const afternoon = d.afternoon;
  const day = parseDate(d.day);
  if (!day) return { afternoon, error: 'absences.error.day' };
  if (dayNumber(day) < dayNumber(a.firstDay!) || dayNumber(day) > dayNumber(a.lastDay!))
    return { afternoon, error: 'absences.error.outside' };
  if (dayNumber(day) === dayNumber(a.firstDay!) && !afternoon) return { afternoon, error: 'absences.error.all' };
  return { day, afternoon };
}

/** Whether several days are meant: then the change asks for the day. */
export function severalDays(a: Absence): boolean {
  return dayNumber(a.firstDay!) < dayNumber(a.lastDay!);
}
