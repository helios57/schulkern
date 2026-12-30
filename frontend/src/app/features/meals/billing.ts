import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { MealBilling, MealRules, MealSingle, MealSubscription } from '../../../gen/schulkern/meals/v1/meals';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { chf, monthYear, siteOf } from './labels';

/** What the lunch costs (REQ-CUST-OPS-004), in the words of the pages: a flat rate per month by the number of weekdays. */

const price = (i18n: I18n, billing: MealBilling | undefined, weekdays: number): string =>
  i18n.t('meals.kv.priceMonth', {
    price: chf(billing?.rates.find((r) => r.weekdays === weekdays)?.priceRappen ?? 0n),
  });

/** The price of a subscription now, and what is planned after it: "Preis ab Februar 2027". */
export function priceFacts(i18n: I18n, rules: MealRules, s: MealSubscription): { key: string; value: string }[] {
  // A weekday without lunch at her site costs nothing.
  const served = siteOf(rules.sites, s.siteId)?.weekdays;
  const n = s.weekdays.filter((d) => served?.includes(d) ?? true).length;
  const next = rules.nextBilling;
  return [
    { key: i18n.t('meals.kv.price'), value: price(i18n, rules.billing, n) },
    ...(next?.validFrom
      ? [
          {
            key: i18n.t('meals.kv.priceFrom', { month: monthYear(i18n, next.validFrom) }),
            value: price(i18n, next, n),
          },
        ]
      : []),
  ];
}

/** The entry of the month of a typed day, before one is typed that of the first open day: what a single meal costs follows the month it is eaten in. */
export function singleOf(singles: readonly MealSingle[], day: LocalDate | undefined): MealSingle | undefined {
  return singles.find((m) => m.month?.year === day?.year && m.month?.month === day?.month);
}

/** What a single meal costs in a month; empty for a day no school year holds. */
export function singleHelp(i18n: I18n, m: MealSingle | undefined, price: I18nKey = 'meals.extra.help'): string {
  if (!m) return '';
  if (m.included) return i18n.t('meals.extra.help.included');
  if (m.priceRappen > 0n) return i18n.t(price, { price: chf(m.priceRappen) });
  return i18n.t('meals.extra.help.free');
}
