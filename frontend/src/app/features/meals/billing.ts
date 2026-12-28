import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  MealBilling,
  MealBillingMode,
  MealRules,
  MealSingle,
  MealSubscription,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { chf, monthYear, siteOf } from './labels';

/** How the lunch is billed (REQ-CUST-OPS-004, slice 7B.6), in the words of the pages. */

const M = MealBillingMode;

/** Per meal where the server says nothing. */
export const modeOf = (rules: MealRules): MealBillingMode => rules.billing?.mode ?? M.MEAL_BILLING_MODE_PER_MEAL;

/** What a month costs for a number of weekdays; 0 weekdays is a single meal without a subscription. */
export const rateOf = (billing: MealBilling | undefined, weekdays: number): bigint =>
  billing?.rates.find((r) => r.weekdays === weekdays)?.priceRappen ?? 0n;

function price(i18n: I18n, billing: MealBilling | undefined, mealRappen: bigint, weekdays: number): string {
  switch (billing?.mode ?? M.MEAL_BILLING_MODE_PER_MEAL) {
    case M.MEAL_BILLING_MODE_FLAT:
      return i18n.t('meals.kv.priceMonth', { price: chf(rateOf(billing, weekdays)) });
    case M.MEAL_BILLING_MODE_NONE:
      return '';
    default:
      return i18n.t('meals.kv.priceEach', { price: chf(mealRappen) });
  }
}

/** The price of a subscription now, and what is planned after it: "Preis ab Februar 2027". */
export function priceFacts(i18n: I18n, rules: MealRules, s: MealSubscription): { key: string; value: string }[] {
  // A weekday without lunch at her site costs nothing.
  const served = siteOf(rules.sites, s.siteId)?.weekdays;
  const n = s.weekdays.filter((d) => served?.includes(d) ?? true).length;
  const next = rules.nextBilling;
  return [
    { key: i18n.t('meals.kv.price'), value: price(i18n, rules.billing, rules.priceRappen, n) },
    ...(next?.validFrom
      ? [{ key: priceFrom(i18n, next.validFrom), value: price(i18n, next, rules.priceRappen, n) }]
      : []),
  ].filter((f) => f.value !== '');
}

const priceFrom = (i18n: I18n, month: LocalDate) => i18n.t('meals.kv.priceFrom', { month: monthYear(i18n, month) });

/** Until when single days change, for the office (`staff`) also after the deadline, and what a cancellation means for the bill. */
export function daysHelp(i18n: I18n, rules: MealRules, staff: boolean): string {
  const cutoff = rules.cutoff;
  switch (modeOf(rules)) {
    case M.MEAL_BILLING_MODE_FLAT:
      return i18n.t(staff ? 'meals.days.help.flat.office' : 'meals.days.help.flat', { cutoff });
    case M.MEAL_BILLING_MODE_NONE:
      return i18n.t(staff ? 'meals.days.help.plain.office' : 'meals.days.help.plain', { cutoff });
    default:
      return i18n.t(staff ? 'meals.days.help.office' : 'meals.days.help', { cutoff });
  }
}

/** The entry of the month of a typed day, before one is typed that of the first open day: what a single meal costs follows the month it is eaten in. */
export function singleOf(singles: readonly MealSingle[], day: LocalDate | undefined): MealSingle | undefined {
  return singles.find((m) => m.month?.year === day?.year && m.month?.month === day?.month);
}

/** What a single meal costs in a month; empty where Schulkern bills nothing, or for a day no school year holds. */
export function singleHelp(i18n: I18n, m: MealSingle | undefined, price: I18nKey = 'meals.extra.help'): string {
  if (!m || m.mode === M.MEAL_BILLING_MODE_NONE) return '';
  if (m.included) return i18n.t('meals.extra.help.included');
  if (m.priceRappen > 0n) return i18n.t(price, { price: chf(m.priceRappen) });
  return i18n.t('meals.extra.help.free');
}
