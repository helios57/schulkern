import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  DayPart,
  StaffAbsence,
  StaffPlaceName,
  StaffPlaces,
  StaffPlan,
  StaffPresence,
  StaffSlot,
  StaffWeek,
} from '../../../gen/schulkern/core/v1/staff_plan';
import type { I18n, I18nKey } from '../i18n/i18n';
import { numericDate } from '../people/labels';

type Texts = Pick<I18n, 't'>;

export const PART_KEYS: Readonly<Record<number, I18nKey>> = {
  [DayPart.DAY_PART_MORNING]: 'staff.part.1',
  [DayPart.DAY_PART_MIDDAY]: 'staff.part.2',
  [DayPart.DAY_PART_AFTERNOON]: 'staff.part.3',
};

/** The letters of the parts in the table: V, M, N. */
const SHORT_KEYS: Readonly<Record<number, I18nKey>> = {
  [DayPart.DAY_PART_MORNING]: 'staff.short.1',
  [DayPart.DAY_PART_MIDDAY]: 'staff.short.2',
  [DayPart.DAY_PART_AFTERNOON]: 'staff.short.3',
};

/** The parts of the school's day, in order. */
export function partsOf(places: StaffPlaces | undefined): DayPart[] {
  return places?.hasMidday
    ? [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON]
    : [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_AFTERNOON];
}

const utc = (d: LocalDate) => new Date(Date.UTC(d.year, d.month - 1, d.day));
const local = (t: Date): LocalDate => ({ year: t.getUTCFullYear(), month: t.getUTCMonth() + 1, day: t.getUTCDate() });

export function addDays(day: LocalDate, days: number): LocalDate {
  const t = utc(day);
  t.setUTCDate(t.getUTCDate() + days);
  return local(t);
}

export const before = (a: LocalDate, b: LocalDate): boolean => utc(a).getTime() < utc(b).getTime();

/** The Monday of the week of a day; for a Saturday or a Sunday the next one, because the plan is about the days to come. */
export function mondayOf(day: LocalDate): LocalDate {
  const weekday = utc(day).getUTCDay();
  return addDays(day, weekday === 0 ? 1 : weekday === 6 ? 2 : 1 - weekday);
}

const nameOf = (list: readonly StaffPlaceName[], id: string) => list.find((x) => x.id === id)?.name ?? '';

/** "Lernwil, Orientierungsschule"; the site is left out where the school has only one or the reader looks at it already. */
export function placeText(i18n: Texts, places: StaffPlaces, siteId: string, levelId: string, withSite = true): string {
  const site = withSite && places.sites.length > 1 ? nameOf(places.sites, siteId) : '';
  return [site, levelId ? nameOf(places.levels, levelId) : i18n.t('staff.wholeSite')]
    .filter((t) => t !== '')
    .join(', ');
}

/** "13.01.2027–15.01.2027", one day alone, and the parts when they are not the whole day. */
export function absenceText(i18n: Texts, a: StaffAbsence, places: StaffPlaces | undefined): string {
  const [first, last] = [numericDate(a.firstDay), numericDate(a.lastDay)];
  const days = first === last ? first : `${first}–${last}`;
  const whole = partsOf(places).every((p) => a.parts.includes(p));
  return whole ? days : `${days} (${a.parts.map((p) => i18n.t(PART_KEYS[p]!)).join(', ')})`;
}

/** The presences of one weekday (0 Monday) of a week. */
export function onDay(week: StaffWeek | undefined, monday: LocalDate, day: number): StaffPresence[] {
  const date = numericDate(addDays(monday, day));
  return (week?.presences ?? []).filter((p) => numericDate(p.day) === date);
}

/**
 * A cell of the table: "V M", "V M *" for a day that differs from the plan, "weg", and with the site where the parts are at another one than the
 * chosen: "V · N in Spielhausen". Empty for nobody there.
 */
export function cellText(
  i18n: Texts,
  places: StaffPlaces,
  presences: readonly StaffPresence[],
  siteId: string,
): string {
  const groups = new Map<string, string[]>();
  for (const p of presences) {
    const where = p.away
      ? i18n.t('staff.away')
      : !p.there
        ? i18n.t('staff.notThere')
        : p.siteId !== siteId && places.sites.length > 1
          ? nameOf(places.sites, p.siteId)
          : '';
    groups.set(where, [...(groups.get(where) ?? []), i18n.t(SHORT_KEYS[p.part]!) + (p.differs ? '*' : '')]);
  }
  return [...groups].map(([where, parts]) => [parts.join(' '), where].filter((t) => t !== '').join(' ')).join(' · ');
}

/**
 * Somebody belongs to the table of a site and a level: she is planned there in the week, or would be. Whoever is planned nowhere, but is away or has
 * a day of her own later, stands at every site, so nobody overlooks her; somebody without a login at the one she was entered for.
 */
export function belongs(week: StaffWeek, siteId: string, levelId: string): boolean {
  if (!siteId && !levelId) return true;
  const slots = week.plans[0]?.slots ?? [];
  const nowhere = !week.presences.length && week.plans.every((p) => !p.slots.length);
  const at = (x: { siteId: string; levelId: string }) =>
    (!siteId || x.siteId === siteId) && (!levelId || x.levelId === levelId);
  return (
    week.presences.some((p) => (p.there || p.away) && at(p)) ||
    slots.some(at) ||
    (nowhere && !levelId && (!week.person?.siteId || week.person.siteId === siteId))
  );
}

/** How many adults are there in a part of a weekday, at the chosen site and with the chosen level. */
export function count(
  weeks: readonly StaffWeek[],
  monday: LocalDate,
  day: number,
  part: DayPart,
  siteId: string,
  levelId: string,
): number {
  return weeks.filter((w) =>
    onDay(w, monday, day).some(
      (p) => p.part === part && p.there && (!siteId || p.siteId === siteId) && (!levelId || p.levelId === levelId),
    ),
  ).length;
}

/** The week in the form: a site and a level for all of it, the parts that are pressed, and the parts that have another place. */
export interface WeekDraft {
  siteId: string;
  levelId: string;
  /** "<weekday>.<part>" of every part she is there. */
  on: readonly string[];
  /** "<weekday>.<part>" → "<site>|<level>" where it is not the week's. */
  other: Readonly<Record<string, string>>;
}

export const slotId = (weekday: number, part: DayPart) => `${weekday}.${part}`;
export const placeId = (siteId: string, levelId: string) => `${siteId}|${levelId}`;

/** A plan in the form: the place that most of its parts have is the week's, the others stand at their part. */
export function draftOf(plan: StaffPlan | undefined, siteId: string): WeekDraft {
  const slots = plan?.slots ?? [];
  const n = new Map<string, number>();
  for (const s of slots) n.set(placeId(s.siteId, s.levelId), (n.get(placeId(s.siteId, s.levelId)) ?? 0) + 1);
  const most = [...n].sort((a, b) => b[1] - a[1])[0]?.[0] ?? placeId(siteId, '');
  const [site, level] = most.split('|') as [string, string];
  const other: Record<string, string> = {};
  for (const s of slots) {
    const at = placeId(s.siteId, s.levelId);
    if (at !== most) other[slotId(s.weekday, s.part)] = at;
  }
  return { siteId: site, levelId: level, on: slots.map((s) => slotId(s.weekday, s.part)), other };
}

/** The week as the server takes it. What was entered for the midday of a school that has none now is sent back as it was. */
export function slotsOf(d: WeekDraft): StaffSlot[] {
  return d.on.map((id) => {
    const [weekday, part] = id.split('.').map(Number) as [number, number];
    const [siteId, levelId] = (d.other[id] ?? placeId(d.siteId, d.levelId)).split('|') as [string, string];
    return { weekday, part, siteId, levelId };
  });
}

/** The plan that holds on a day. */
export function planOn(week: StaffWeek | undefined, day: LocalDate): StaffPlan | undefined {
  return (week?.plans ?? []).filter((p) => p.from && !before(day, p.from)).at(-1);
}

/** The first days of the plans that a save from a day on replaces. */
export function replaced(week: StaffWeek | undefined, from: LocalDate): string[] {
  return (week?.plans ?? [])
    .filter((p) => p.from && !before(p.from, from) && numericDate(p.from) !== numericDate(from))
    .map((p) => numericDate(p.from));
}
