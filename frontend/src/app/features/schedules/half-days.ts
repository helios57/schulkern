import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  SchedulePeriod,
  ScheduleRequest,
  ScheduleRequestState,
  ScheduleRule,
  ScheduleWarning,
} from '../../../gen/schulkern/schedules/v1/schedules';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

/** The half-days of a week. */
export const HALF_DAYS = 10;
/** The added middays behind them (REQ-CUST-ACAD-003), Monday to Friday: a week on a page is a text of fifteen characters. */
const DAYS = 5;
/** No half-day and no midday at all. */
export const NONE = '0'.repeat(HALF_DAYS + DAYS);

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
  /** The place in the week's text: 0 Monday morning … 4 Friday morning, 5 Monday afternoon … 9 Friday afternoon, 10 Monday midday … 14. */
  index: number;
  /** "Mo". */
  day: I18nKey;
  state: HalfDayState;
}

export interface HalfDayRow {
  label: I18nKey;
  cells: HalfDayCell[];
  /** The row of the middays. */
  midday?: true;
}

/** The week of a page: the ten half-days and the added middays of the server. */
export function weekText(halfDays: string, addedMiddays: string): string {
  return halfDays + (addedMiddays || '0'.repeat(DAYS));
}

/** How a weekday (0 Monday) has its midday: with both half-days it is included, with one it can be added, else there is none. */
export function middayOf(week: string, day: number): 'included' | 'free' | 'none' {
  const halves = (week[day] === '1' ? 1 : 0) + (week[day + DAYS] === '1' ? 1 : 0);
  return halves === 2 ? 'included' : halves === 1 ? 'free' : 'none';
}

/** Whether she is there at midday on a weekday. */
export function thereAtMidday(week: string, day: number): boolean {
  const how = middayOf(week, day);
  return how === 'included' || (how === 'free' && week[HALF_DAYS + day] === '1');
}

/** The added middays that the half-days of the week can have, as the server stores them. */
export function addedMiddays(week: string): string {
  return DAY_KEYS.map((_, day) => (middayOf(week, day) === 'free' && week[HALF_DAYS + day] === '1' ? '1' : '0')).join(
    '',
  );
}

/** The weekdays whose midday falls away with a half-day: the included one with one of the two, the added one with the only one. */
export function lostMiddays(base: string, week: string): I18nKey[] {
  return DAY_KEYS.filter((_, day) => {
    const [how, added] = [middayOf(week, day), week[HALF_DAYS + day] === '1'];
    return added ? how === 'none' : how !== 'included' && middayOf(base, day) === 'included';
  });
}

/** The number of half-days of a week. */
export function count(week: string): number {
  return [...week.slice(0, HALF_DAYS)].filter((c) => c === '1').length;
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
  const p = [schedule.current, ...schedule.upcoming].find(
    (x) => x && isoDay(x.from) <= day && day <= isoDay(x.through),
  );
  return p && weekText(p.halfDays, p.addedMiddays);
}

/** No half-day is switched: what a guardian changed on a week, "1" or "0" for a half-day she switched, "-" for the others. */
export const UNTOUCHED = '-'.repeat(HALF_DAYS + DAYS);

/** A week with what she switched. */
export function withSwitches(week: string, switched: string): string {
  return [...week].map((c, i) => (switched[i] === '-' ? c : switched[i])).join('');
}

/** What is switched after she changed the shown week: a half-day that is back as it was is not switched any more. */
export function switchedTo(week: string, switched: string, wished: string): string {
  const shown = withSwitches(week, switched);
  return [...wished].map((c, i) => (c === shown[i] ? switched[i] : c === week[i] ? '-' : c)).join('');
}

const stateOf = (was: boolean, will: boolean): HalfDayState => (will ? (was ? 'on' : 'new') : was ? 'gone' : 'off');

/** The week as rows of five, mornings, middays when the school has one, and afternoons, each cell with what the change does to it. */
export function weekRows(before: string, after: string = before, midday = false): HalfDayRow[] {
  const half = (label: I18nKey, from: number): HalfDayRow => ({
    label,
    cells: DAY_KEYS.map((day, i) => ({
      index: from + i,
      day,
      state: stateOf(before[from + i] === '1', after[from + i] === '1'),
    })),
  });
  const noon: HalfDayRow = {
    label: 'schedules.midday',
    midday: true,
    cells: DAY_KEYS.map((day, i) => ({
      index: HALF_DAYS + i,
      day,
      state: stateOf(thereAtMidday(before, i), thereAtMidday(after, i)),
    })),
  };
  return [half('schedules.morning', 0), ...(midday ? [noon] : []), half('schedules.afternoon', DAYS)];
}

/**
 * A request for middays alone. The wish says so, not what is left of it on the timetable of now: a half-day that another request has already
 * brought is approved without changing anything, and an approved request holds the weeks of that moment, in
 * which the middays still differ. The server asks the same (`no_midday`).
 */
export function onlyMidday(
  r: Pick<ScheduleRequest, 'before' | 'after' | 'beforeMiddays' | 'afterMiddays' | 'state'>,
): boolean {
  const approved = r.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_APPROVED;
  return r.before === r.after && (!approved || r.beforeMiddays !== r.afterMiddays);
}

/** A change with its day, when the weeks from the asked day on are like that already: "dazu: Fr Vormittag, erst ab 02.11.2026". */
export function laterText(
  i18n: Texts,
  text: string,
  asked: LocalDate | undefined,
  changes: LocalDate | undefined,
): string {
  return changes && asked && isoDay(asked) < isoDay(changes)
    ? i18n.t('schedules.change.later', { change: text, date: numericDate(changes) })
    : text;
}

/** The half-days and the added middays of a week in words, in the order people read it: "Mo Vormittag, Mo Mittag, Di Vormittag". */
export function names(i18n: Texts, week: string): string {
  const out: string[] = [];
  for (let day = 0; day < 5; day++) {
    for (const [offset, key] of [
      [0, 'schedules.halfDay.morning'],
      [HALF_DAYS, 'schedules.halfDay.midday'],
      [DAYS, 'schedules.halfDay.afternoon'],
    ] as const) {
      if (week[day + offset] === '1') out.push(i18n.t(key, { day: i18n.t(DAY_KEYS[day]!) }));
    }
  }
  return out.join(', ');
}

/**
 * What a change does, in words: "dazu: Fr Vormittag · weg: Do Mittag, Do Nachmittag"; "keine Änderung" for none. A midday stands there when it is
 * added and when it falls away with a half-day; one that comes with the second half-day of its day says nothing new. A school without a midday
 * names none.
 */
export function changeText(i18n: Texts, before: string, after: string, midday: boolean): string {
  const halves = (a: string, b: string) =>
    [...a.slice(0, HALF_DAYS)].map((c, i) => (c === '1' && b[i] !== '1' ? '1' : '0')).join('');
  const noons = (is: (day: number) => boolean) => DAY_KEYS.map((_, day) => (midday && is(day) ? '1' : '0')).join('');
  const added = addedMiddays(after);
  const more = names(i18n, halves(after, before) + noons((day) => added[day] === '1' && !thereAtMidday(before, day)));
  const gone = names(
    i18n,
    halves(before, after) + noons((day) => thereAtMidday(before, day) && !thereAtMidday(after, day)),
  );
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
