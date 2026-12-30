import { GrpcError } from 'nggorpc';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  Allergen,
  MealDay,
  MealDayState,
  MealLine,
  MealLineKind,
  MealMenu,
  MealRules,
  MealSite,
  MealSubscription,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, zurichDateTime, monthYear as monthOf } from '../../core/people/labels';

/** The texts of the lunch pages, built from what the server sends. */

/** The menus in the order the pages show them. */
export const MENUS: readonly MealMenu[] = [
  MealMenu.MEAL_MENU_STANDARD,
  MealMenu.MEAL_MENU_VEGETARIAN,
  MealMenu.MEAL_MENU_VEGAN,
];

const MENU_KEYS: Readonly<Partial<Record<MealMenu, I18nKey>>> = {
  [MealMenu.MEAL_MENU_STANDARD]: 'meals.menu.standard',
  [MealMenu.MEAL_MENU_VEGETARIAN]: 'meals.menu.vegetarian',
  [MealMenu.MEAL_MENU_VEGAN]: 'meals.menu.vegan',
};

/** Monday to Friday, as the server counts them. */
export const WEEKDAYS = [1, 2, 3, 4, 5] as const;

const DAY_KEYS: readonly I18nKey[] = [
  'meals.day.1',
  'meals.day.2',
  'meals.day.3',
  'meals.day.4',
  'meals.day.5',
  'meals.day.6',
  'meals.day.7',
];

const SHORT_KEYS: readonly I18nKey[] = [
  'meals.short.1',
  'meals.short.2',
  'meals.short.3',
  'meals.short.4',
  'meals.short.5',
  'meals.short.6',
  'meals.short.7',
];

export function menuName(i18n: I18n, menu: MealMenu): string {
  const key = MENU_KEYS[menu];
  return key ? i18n.t(key) : '';
}

/** The names of the allergen groups of the LIV by their number, from the dictionaries. */
const ALLERGEN_KEYS: Readonly<Partial<Record<number, I18nKey>>> = {
  1: 'meals.allergen.1',
  2: 'meals.allergen.2',
  3: 'meals.allergen.3',
  4: 'meals.allergen.4',
  5: 'meals.allergen.5',
  6: 'meals.allergen.6',
  7: 'meals.allergen.7',
  8: 'meals.allergen.8',
  9: 'meals.allergen.9',
  10: 'meals.allergen.10',
  11: 'meals.allergen.11',
  12: 'meals.allergen.12',
  13: 'meals.allergen.13',
  14: 'meals.allergen.14',
};

/** The name of a group; one without a name reads as its number, so an allergy never disappears. */
export function allergenName(i18n: I18n, a: Allergen): string {
  const key = ALLERGEN_KEYS[a];
  return key ? i18n.t(key) : String(a);
}

/** 1 Monday … 7 Sunday of a day. */
export function weekdayOf(day: LocalDate): number {
  return ((new Date(Date.UTC(day.year, day.month - 1, day.day)).getUTCDay() + 6) % 7) + 1;
}

export function weekdayName(i18n: I18n, weekday: number): string {
  return i18n.t(DAY_KEYS[weekday - 1]!);
}

/** "Dienstag, Donnerstag". */
export function weekdayNames(i18n: I18n, weekdays: readonly number[]): string {
  return weekdays.map((d) => weekdayName(i18n, d)).join(', ');
}

/** "Di, Do". */
export function shortNames(i18n: I18n, weekdays: readonly number[]): string {
  return weekdays.map((d) => i18n.t(SHORT_KEYS[d - 1]!)).join(', ');
}

/** "Do 12.11.2026". */
export function dayText(i18n: I18n, day: LocalDate | undefined): string {
  return day ? `${i18n.t(SHORT_KEYS[weekdayOf(day) - 1]!)} ${numericDate(day)}` : '';
}

/** "2 Mahlzeiten pro Woche". */
export function perWeek(i18n: I18n, n: number): string {
  return i18n.t(n === 1 ? 'meals.perWeek.one' : 'meals.perWeek.many', { n });
}

const ON_KEYS: readonly I18nKey[] = ['meals.on.1', 'meals.on.2', 'meals.on.3', 'meals.on.4', 'meals.on.5'];

/** The site with the ID; the first one for an ID the rules do not know. */
export function siteOf(sites: readonly MealSite[], id: string): MealSite | undefined {
  return sites.find((s) => s.siteId === id) ?? sites[0];
}

/** The site's name where the school has more than one, else empty: a school with one site reads nothing about sites. */
export function siteName(sites: readonly MealSite[], id: string): string {
  return sites.length > 1 ? (siteOf(sites, id)?.name ?? '') : '';
}

/** "Am Standort Spielhausen gibt es Mittagessen nur montags, dienstags und donnerstags." */
export function servedText(i18n: I18n, rules: MealRules, siteId: string): string {
  const site = siteOf(rules.sites, siteId);
  const locale = i18n.locale();
  const days = new Intl.ListFormat(locale === 'en' ? 'en-GB' : locale, { type: 'conjunction' }).format(
    (site?.weekdays ?? []).map((d) => i18n.t(ON_KEYS[d - 1]!)),
  );
  const name = siteName(rules.sites, siteId);
  if (!days) return i18n.t('meals.served.none');
  return name ? i18n.t('meals.served.site', { site: name, days }) : i18n.t('meals.served', { days });
}

/** An amount of Rappen as the pages write it: "CHF 66.50", a credit "−CHF 9.50". */
export function chf(rappen: bigint | number): string {
  const n = Number(rappen);
  const abs = Math.abs(n);
  return `${n < 0 ? '−' : ''}CHF ${Math.floor(abs / 100)}.${String(abs % 100).padStart(2, '0')}`;
}

/** The day after or before a day. */
export function addDays(day: LocalDate, n: number): LocalDate {
  const d = new Date(Date.UTC(day.year, day.month - 1, day.day + n));
  return { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate() };
}

/** "November 2026" for a day of the month. */
export function monthYear(i18n: I18n, day: LocalDate): string {
  return monthOf(i18n.locale(), day);
}

/** What a line is for: "Pauschale November 2026", "Kulanz". */
export function lineTitle(i18n: I18n, line: MealLine): string {
  switch (line.kind) {
    case MealLineKind.MEAL_LINE_KIND_GOODWILL:
      return i18n.t('meals.line.goodwill');
    case MealLineKind.MEAL_LINE_KIND_ADJUSTMENT:
      return i18n.t('meals.line.fewer');
    case MealLineKind.MEAL_LINE_KIND_SINGLE:
      return i18n.t('meals.line.single');
    default:
      return i18n.t('meals.line.flat', { month: monthYear(i18n, line.day!) });
  }
}

/** What a line is about: "2 Wochentage", the month that was taken back, or the day of a single meal. */
export function lineDetail(i18n: I18n, line: MealLine): string {
  const n = line.flatWeekdays;
  if (n === 0) return dayText(i18n, line.day);
  if (line.kind !== MealLineKind.MEAL_LINE_KIND_SUBSCRIPTION) return monthYear(i18n, line.day!);
  return i18n.t(n === 1 ? 'meals.flatDays.one' : 'meals.flatDays.many', { n });
}

/** The days of a subscription: "ab 03.11.2026 bis 18.12.2026". */
export function duration(i18n: I18n, s: MealSubscription): string {
  const from = numericDate(s.firstDay);
  return s.lastDay
    ? i18n.t('meals.kv.duration.ends', { from, to: numericDate(s.lastDay) })
    : i18n.t('meals.kv.duration.open', { from });
}

/** Under a day: the menu, or when the meal was cancelled. */
export function dayMeta(i18n: I18n, day: MealDay): string {
  if (day.state === MealDayState.MEAL_DAY_STATE_ON || !day.cancelledAt)
    return day.extra ? `${i18n.t('meals.days.extra')} · ${menuName(i18n, day.menu)}` : menuName(i18n, day.menu);
  const [date, time] = zurichDateTime(day.cancelledAt).split(', ');
  return date === numericDate(day.day)
    ? i18n.t('meals.days.cancelledAt', { time: time ?? '' })
    : i18n.t('meals.days.cancelledOn', { date: date ?? '', time: time ?? '' });
}

/** "Mirjam Keller und Daniel Keller werden informiert." */
export function toldText(i18n: I18n, names: readonly string[]): string {
  return i18n.t(names.length === 1 ? 'meals.told.one' : 'meals.told.many', {
    names: new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(names),
  });
}

const ERRORS: Readonly<Record<string, I18nKey>> = {
  weekdays: 'meals.error.weekdays',
  first_day: 'meals.error.first_day',
  first_day_past: 'meals.error.first_day_past',
  outside_year: 'meals.error.outside_year',
  no_meals: 'meals.error.no_meals',
  already_subscribed: 'meals.error.already_subscribed',
  day_past: 'meals.error.day_past',
  no_meal: 'meals.error.no_meal',
  after_cutoff: 'meals.error.after_cutoff',
  absent: 'meals.error.absent',
  no_subscription: 'meals.error.no_subscription',
  already_booked: 'meals.error.already_booked',
  guest: 'meals.error.guest',
  not_month_end: 'meals.error.not_month_end',
  no_lunch_day: 'meals.error.no_lunch_day',
  subscription_begun: 'meals.error.subscription_begun',
  subscription_over: 'meals.error.subscription_over',
  subscription: 'meals.error.replaced',
  not_ended: 'meals.error.not_ended',
  weekdays_office: 'meals.error.weekdays_office',
  away: 'meals.error.away',
  stale: 'meals.error.replaced',
  first_month_past: 'meals.error.first_month_past',
  not_billed: 'meals.error.not_billed',
};

/** A day as a number that grows with it. */
export const ordinal = (d: LocalDate): number => d.year * 10000 + d.month * 100 + d.day;

/** The later of two days; the first without a second one. */
export const laterDay = (a: LocalDate, b: LocalDate | undefined): LocalDate => (b && ordinal(b) > ordinal(a) ? b : a);

/** Whether the server refused a weekday on which the site serves no lunch. */
export function notServed(error: unknown): boolean {
  return error instanceof GrpcError && error.message === 'weekday_not_served';
}

/** What a refusal of the server means, in words. */
export function errorText(i18n: I18n, error: unknown): string {
  const key = error instanceof GrpcError ? ERRORS[error.message] : undefined;
  return i18n.t(key ?? 'meals.error.failed');
}
