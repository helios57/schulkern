import {
  Absence,
  AbsenceCategory,
  AbsenceDays,
  AbsenceHalf,
  AbsenceState,
} from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { weekdayName } from '../../core/format/weekdays';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

/** The element of the first selector that finds one. */
export function first(host: HTMLElement, selectors: readonly string[]): HTMLElement | undefined {
  return selectors.map((s) => host.querySelector<HTMLElement>(s)).find((el) => el !== null) ?? undefined;
}

/** The number of a day, for comparing and stepping. */
export function dayNumber(d: LocalDate): number {
  return Date.UTC(d.year, d.month - 1, d.day) / 86_400_000;
}

/** The day `n` days after `d`. */
export function plusDays(d: LocalDate, n: number): LocalDate {
  const at = new Date((dayNumber(d) + n) * 86_400_000);
  return { year: at.getUTCFullYear(), month: at.getUTCMonth() + 1, day: at.getUTCDate() };
}

/** "Di, 17.11.2026" */
export function shortDay(d: LocalDate | undefined, locale: string): string {
  if (!d) return '';
  // Day 4 of the epoch was a Monday; Sunday is 7.
  const weekday = ((((dayNumber(d) - 4) % 7) + 7) % 7) + 1;
  return `${weekdayName(weekday, locale, 'short')}, ${numericDate(d)}`;
}

/** "Di, 17.11.2026" or "Fr, 14.05.2027 bis Di, 18.05.2027" */
export function spanText(i18n: I18n, a: Pick<AbsenceDays, 'firstDay' | 'lastDay'>): string {
  const first = shortDay(a.firstDay, i18n.locale());
  const last = shortDay(a.lastDay, i18n.locale());
  return first === last ? first : i18n.t('absences.span', { first, last });
}

/** "Fr, 14.05.2027 bis Di, 18.05.2027; Mi, 19.05.2027, Vormittag": days as the server names them; a whole day has no word of its own. */
export function daysText(i18n: I18n, list: readonly AbsenceDays[]): string {
  return list
    .map((d) => spanText(i18n, d) + (d.half === AbsenceHalf.ABSENCE_HALF_DAY ? '' : `, ${halfText(i18n, d.half)}`))
    .join('; ');
}

const HALVES: Readonly<Record<number, I18nKey>> = {
  [AbsenceHalf.ABSENCE_HALF_DAY]: 'absences.half.day',
  [AbsenceHalf.ABSENCE_HALF_MORNING]: 'absences.half.am',
  [AbsenceHalf.ABSENCE_HALF_AFTERNOON]: 'absences.half.pm',
};

/** "Ganzer Tag", "Vormittag", "Nachmittag" */
export function halfText(i18n: I18n, half: AbsenceHalf): string {
  return i18n.t(HALVES[half] ?? 'absences.half.day');
}

const BUILTIN: Readonly<Record<string, I18nKey>> = {
  ILLNESS: 'absences.category.ILLNESS',
  APPOINTMENT: 'absences.category.APPOINTMENT',
  FAMILY: 'absences.category.FAMILY',
};

/** The reason as the reader reads it: a built-in one translated, else the school's own words. */
export function categoryText(i18n: I18n, c: AbsenceCategory | undefined): string {
  if (!c) return '';
  const key = BUILTIN[c.builtin];
  return key && !c.label ? i18n.t(key) : c.label;
}

/** The chip of an absence: what it says and how it looks. */
export interface StateLook {
  id: string;
  key: I18nKey;
  tone: 'ok' | 'warn' | 'danger' | 'accent';
}

export function stateLook(a: Pick<Absence, 'state'>): StateLook {
  switch (a.state) {
    case AbsenceState.ABSENCE_STATE_REQUESTED:
      return { id: 'requested', key: 'absences.state.requested', tone: 'warn' };
    case AbsenceState.ABSENCE_STATE_CONFIRMED:
      return { id: 'confirmed', key: 'absences.state.confirmed', tone: 'ok' };
    case AbsenceState.ABSENCE_STATE_DECLINED:
      return { id: 'declined', key: 'absences.state.declined', tone: 'danger' };
    case AbsenceState.ABSENCE_STATE_WITH_SCHOOL:
      return { id: 'with-school', key: 'absences.state.withSchool', tone: 'accent' };
    case AbsenceState.ABSENCE_STATE_SENT:
      return { id: 'sent', key: 'absences.state.sent', tone: 'accent' };
    default:
      return { id: 'active', key: 'absences.state.active', tone: 'ok' };
  }
}

/** The next weekday after or before the day; holidays stay, the page says that there is no school then. */
export function nextSchoolday(d: LocalDate, by: -1 | 1): LocalDate {
  let next = plusDays(d, by);
  while ([0, 6].includes(new Date(dayNumber(next) * 86_400_000).getUTCDay())) next = plusDays(next, by);
  return next;
}

/** A day as "2026-11-02". */
export function isoOfDay(d: LocalDate): string {
  return new Date(dayNumber(d) * 86_400_000).toISOString().slice(0, 10);
}

/** "2026-11-02" as a day; undefined for anything else. */
export function dayOfIso(text: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text);
  const day = m && { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) };
  return day && numericDate(plusDays(day, 0)) === numericDate(day) ? day : undefined;
}
