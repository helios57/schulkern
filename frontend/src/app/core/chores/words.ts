import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Chore, ChoreAssignment, ChoreClass, ChorePupil } from '../../../gen/schulkern/core/v1/chores';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import type { I18n, I18nKey } from '../i18n/i18n';
import type { Place, PlaceChoice } from '../lists/place-filter';
import { numericDate } from '../people/labels';
import { addDays } from '../staff/week';

type Texts = Pick<I18n, 't' | 'locale'>;

export const WEEKDAYS = [1, 2, 3, 4, 5] as const;
export const PARTS: readonly { readonly id: DayPart; readonly key: I18nKey }[] = [
  { id: DayPart.DAY_PART_MORNING, key: 'chores.part.1' },
  { id: DayPart.DAY_PART_MIDDAY, key: 'chores.part.2' },
  { id: DayPart.DAY_PART_AFTERNOON, key: 'chores.part.3' },
];

/** "Mo": a weekday from 1, Monday. */
export function weekdayName(i18n: Texts, n: number, style: 'short' | 'long' = 'short'): string {
  // 5 January 2026 is a Monday.
  return new Intl.DateTimeFormat(i18n.locale(), { weekday: style, timeZone: 'utc' })
    .format(new Date(Date.UTC(2026, 0, 4 + n)))
    .replace('.', '');
}

export const listed = (i18n: Texts, words: readonly string[]) =>
  new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(words);

/** "Mi · Mittag · 2 Kinder": when a chore is done and how many children it takes; nothing for what goes without saying. */
export function choreLine(i18n: Texts, c: Chore): string {
  return [
    c.weekdays.length > 0 && c.weekdays.length < WEEKDAYS.length
      ? listed(
          i18n,
          c.weekdays.map((d) => weekdayName(i18n, d)),
        )
      : '',
    listed(
      i18n,
      PARTS.filter((p) => c.parts.includes(p.id)).map((p) => i18n.t(p.key)),
    ),
    c.seats === 1 ? i18n.t('chores.seats.one') : c.seats ? i18n.t('chores.seats.n', { n: c.seats }) : '',
    c.standsIn ? i18n.t('chores.standsIn.short') : '',
    c.extra ? i18n.t('chores.extra.short') : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

/** "kommt um 10:00, geht um 12:00, noch nicht abgehakt, heute: Oben" */
export function remark(i18n: Texts, p: ChorePupil, open: boolean, today: boolean): string {
  return [
    p.comes && i18n.t('chores.comes', { time: p.comes }),
    p.leaves && i18n.t('chores.leaves', { time: p.leaves }),
    open && i18n.t('chores.notTicked'),
    p.today.length > 0 && i18n.t(today ? 'chores.hasToday' : 'chores.hasThatDay', { list: listed(i18n, p.today) }),
  ]
    .filter(Boolean)
    .join(', ');
}

/** What a group of buttons is about: "Finn G., Oben". */
export const both = (name: string, chore: string) => `${name}, ${chore}`;

const same = (a: LocalDate | undefined, b: LocalDate | undefined) => numericDate(a) === numericDate(b);
export const sameDay = same;
export const dayNumber = (d: LocalDate | undefined) => (d ? d.year * 10_000 + d.month * 100 + d.day : 0);

/** 1 for Monday to 7 for Sunday. */
export const weekdayOf = (d: LocalDate) => new Date(Date.UTC(d.year, d.month - 1, d.day)).getUTCDay() || 7;

/** The next or the last day from Monday to Friday. */
export function nextWeekday(d: LocalDate, step: 1 | -1): LocalDate {
  let day = addDays(d, step);
  while (weekdayOf(day) > 5) day = addDays(day, step);
  return day;
}

/** The ISO week of a Monday. */
export function weekNumber(monday: LocalDate): number {
  const thursday = new Date(Date.UTC(monday.year, monday.month - 1, monday.day + 3));
  const first = Date.UTC(thursday.getUTCFullYear(), 0, 1);
  return Math.floor((thursday.getTime() - first) / (7 * 86_400_000)) + 1;
}

/** "Woche 41", "Wochen 41–43", "Epoche 2" or the day: for when a chore is given. */
export function whenText(i18n: Texts, a: ChoreAssignment): string {
  if (a.term) return i18n.t('chores.term', { n: a.term.number });
  if (a.day) return `${weekdayName(i18n, weekdayOf(a.day), 'long')}, ${numericDate(a.day)}`;
  if (!a.firstWeek || !a.lastWeek) return '';
  const [first, last] = [weekNumber(a.firstWeek), weekNumber(a.lastWeek)];
  return same(a.firstWeek, a.lastWeek) ? i18n.t('chores.week', { n: first }) : i18n.t('chores.weeks', { first, last });
}

const REFUSED: Readonly<Record<string, I18nKey>> = {
  holiday_week: 'chores.error.holidayWeek',
  holiday_weeks: 'chores.error.holidayWeeks',
  weeks: 'chores.error.weeks',
  week_not_started: 'chores.error.weekNotStarted',
  no_school: 'chores.error.noSchool',
  day_not_started: 'chores.error.dayNotStarted',
  week_over: 'chores.error.weekOver',
  term_over: 'chores.error.termOver',
  excused: 'chores.error.excused',
  checked: 'chores.error.checked',
  own_child: 'chores.error.ownChild',
  not_in_class: 'chores.error.notInClass',
  name: 'chores.error.nameTaken',
  no_epochs: 'chores.error.noEpochs',
};
const CHANGED = ['not_skipped', 'has_it', 'archived', 'chore', 'assignment', 'period', 'class', 'student_id'];

/** Why a change was not saved. */
export function refusalKey(message: string): I18nKey {
  return REFUSED[message] ?? (CHANGED.includes(message) ? 'chores.error.changed' : 'chores.error.save');
}

export const refusalOf = (error: unknown): I18nKey => refusalKey(error instanceof GrpcError ? error.message : '');

/** A day in the address of the page, "2027-01-11", and back; nothing for anything else. */
export const isoOf = (d: LocalDate | undefined): string | null =>
  d ? `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}` : null;
export function dayOf(iso: string | null): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso ?? '');
  return m ? { year: +m[1]!, month: +m[2]!, day: +m[3]! } : undefined;
}

/** What the page is narrowed to: always one list. */
export interface Chosen {
  readonly sites: readonly Place[];
  readonly levels: readonly Place[];
  /** The lists at the site and the level: more than one when they are kept by class. */
  readonly lists: readonly ChoreClass[];
  readonly place: PlaceChoice;
  readonly list: ChoreClass | undefined;
}

const places = (all: readonly Place[]) => all.filter((p, i) => p.id && all.findIndex((x) => x.id === p.id) === i);

/** The site first, then the levels that have a list there, then the class; what was picked holds as long as there is a list for it, else her own opens. */
export function chosenList(all: readonly ChoreClass[], picked: PlaceChoice, classId: string): Chosen {
  const first = (lists: readonly ChoreClass[]) => lists.find((l) => l.own) ?? lists[0];
  const sites = places(all.map((l) => ({ id: l.siteId, name: l.siteName })));
  const siteId = sites.some((s) => s.id === picked.siteId) ? picked.siteId : (first(all)?.siteId ?? '');
  const here = all.filter((l) => l.siteId === siteId);
  const levels = places(here.map((l) => ({ id: l.rules!.levelId, name: l.rules!.levelName })));
  const levelId = levels.some((l) => l.id === picked.levelId) ? picked.levelId : (first(here)?.rules?.levelId ?? '');
  const lists = here.filter((l) => l.rules!.levelId === levelId);
  return {
    sites,
    levels,
    lists,
    place: { siteId, levelId },
    list: lists.find((l) => l.classId && l.classId === classId) ?? first(lists),
  };
}
