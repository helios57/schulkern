import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { SchedulePeriod, ScheduleRule, ScheduleWarning } from '../../../gen/schulkern/schedules/v1/schedules';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

/** The half-days of a week. */
export const HALF_DAYS = 10;
/** No half-day at all. */
export const NONE = '0'.repeat(HALF_DAYS);

type Texts = Pick<I18n, 't'>;

const DAY_KEYS: readonly I18nKey[] = [
  'schedules.day.1',
  'schedules.day.2',
  'schedules.day.3',
  'schedules.day.4',
  'schedules.day.5',
];

/** How a half-day stands under a change: attended before and after, new, dropped, or free before and after. */
export type HalfDayState = 'on' | 'new' | 'gone' | 'off';

export interface HalfDayCell {
  /** The place in the week's text: 0 Monday morning … 4 Friday morning, 5 Monday afternoon … 9 Friday afternoon. */
  index: number;
  /** "Mo". */
  day: I18nKey;
  state: HalfDayState;
}

export interface HalfDayRow {
  label: I18nKey;
  cells: HalfDayCell[];
}

/** The number of half-days of a week. */
export function count(week: string): number {
  return week.split('').filter((c) => c === '1').length;
}

/** A week with one half-day switched. */
export function toggled(week: string, index: number): string {
  return week.slice(0, index) + (week[index] === '1' ? '0' : '1') + week.slice(index + 1);
}

/** The week that holds on a day ("2026-10-19"): the one of today or an approved later one; undefined for a day in none of them. */
export function weekOn(
  schedule: { current?: SchedulePeriod | undefined; upcoming: readonly SchedulePeriod[] },
  day: string,
): string | undefined {
  return [schedule.current, ...schedule.upcoming].find((p) => p && isoDay(p.from) <= day && day <= isoDay(p.through))
    ?.halfDays;
}

/** No half-day is switched: what a guardian changed on a week, "1" or "0" for a half-day she switched, "-" for the others. */
export const UNTOUCHED = '-'.repeat(HALF_DAYS);

/** A week with what she switched. */
export function withSwitches(week: string, switched: string): string {
  return [...week].map((c, i) => (switched[i] === '-' ? c : switched[i])).join('');
}

/** What is switched after she changed the shown week: a half-day that is back as it was is not switched any more. */
export function switchedTo(week: string, switched: string, wished: string): string {
  const shown = withSwitches(week, switched);
  return [...wished].map((c, i) => (c === shown[i] ? switched[i] : c === week[i] ? '-' : c)).join('');
}

/** The week as two rows of five, mornings then afternoons, each cell with what the change does to it. */
export function weekRows(before: string, after: string = before): HalfDayRow[] {
  return (['schedules.morning', 'schedules.afternoon'] as const).map((label, half) => ({
    label,
    cells: DAY_KEYS.map((day, i) => {
      const index = half * 5 + i;
      const was = before[index] === '1';
      const will = after[index] === '1';
      return { index, day, state: will ? (was ? 'on' : 'new') : was ? 'gone' : 'off' };
    }),
  }));
}

/** The half-days of a week in words, in the order people read it: "Mo Vormittag, Mo Nachmittag, Di Vormittag". */
export function names(i18n: Texts, week: string): string {
  const out: string[] = [];
  for (let day = 0; day < 5; day++) {
    for (const [offset, key] of [
      [0, 'schedules.halfDay.morning'],
      [5, 'schedules.halfDay.afternoon'],
    ] as const) {
      if (week[day + offset] === '1') out.push(i18n.t(key, { day: i18n.t(DAY_KEYS[day]!) }));
    }
  }
  return out.join(', ');
}

/** What a change does, in words: "dazu: Fr Vormittag · weg: Do Nachmittag"; "keine Änderung" for none. */
export function changeText(i18n: Texts, before: string, after: string): string {
  const only = (a: string, b: string) => [...a].map((c, i) => (c === '1' && b[i] !== '1' ? '1' : '0')).join('');
  const more = names(i18n, only(after, before));
  const gone = names(i18n, only(before, after));
  const parts = [
    more && i18n.t('schedules.change.added', { days: more }),
    gone && i18n.t('schedules.change.removed', { days: gone }),
  ].filter(Boolean);
  return parts.join(' · ') || i18n.t('schedules.change.none');
}

/** "7 Halbtage", "1 Halbtag". */
export function countText(i18n: Texts, n: number): string {
  return i18n.t(n === 1 ? 'schedules.count.one' : 'schedules.count.other', { n });
}

/** A rule the change does not follow, in one sentence. */
export function warningText(i18n: Texts, w: ScheduleWarning): string {
  switch (w.rule) {
    case ScheduleRule.SCHEDULE_RULE_BELOW_MINIMUM:
      return i18n.t(w.halfDays === 1 ? 'schedules.warn.minimum.one' : 'schedules.warn.minimum', {
        n: w.halfDays,
        min: w.minimum,
      });
    case ScheduleRule.SCHEDULE_RULE_MANDATORY_MISSING:
      return i18n.t(count(w.missing) === 1 ? 'schedules.warn.mandatory.one' : 'schedules.warn.mandatory', {
        days: names(i18n, w.missing),
        level: w.levelName,
      });
    case ScheduleRule.SCHEDULE_RULE_NOTICE:
      return i18n.t('schedules.warn.notice', { n: w.noticeDays, date: numericDate(w.earliest) });
    case ScheduleRule.SCHEDULE_RULE_NOT_EPOCH_START:
      return i18n.t('schedules.warn.epoch', { date: numericDate(w.earliest) });
    default:
      return '';
  }
}

/** A whole number of a field in a range; undefined for anything else. */
export function whole(text: string, from: number, to: number): number | undefined {
  const n = /^\s*\d{1,4}\s*$/.test(text) ? Number(text) : NaN;
  return n >= from && n <= to ? n : undefined;
}

/** The day before or after a day by a number of days, in the calendar. */
export function addDays(d: LocalDate, days: number): LocalDate {
  const at = new Date(Date.UTC(d.year, d.month - 1, d.day + days));
  return { year: at.getUTCFullYear(), month: at.getUTCMonth() + 1, day: at.getUTCDate() };
}

/** The Monday after a day: where the form starts. */
export function nextMonday(d: LocalDate): LocalDate {
  const weekday = new Date(Date.UTC(d.year, d.month - 1, d.day)).getUTCDay();
  return addDays(d, (8 - weekday) % 7 || 7);
}

const pad = (n: number) => String(n).padStart(2, '0');

/** The value of a date field: "2026-10-19". */
export function isoDay(d: LocalDate | undefined): string {
  return d ? `${d.year}-${pad(d.month)}-${pad(d.day)}` : '';
}

/** The day of a date field; undefined while it is empty or no day. */
export function dayOf(iso: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso);
  return m ? { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) } : undefined;
}
