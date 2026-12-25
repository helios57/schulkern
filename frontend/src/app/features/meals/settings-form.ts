import {
  MealBilling,
  MealBillingMode,
  MealPeriod,
  MealSettings,
  MealSite,
  MealWeekdaysBy,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18nKey } from '../../core/i18n/i18n';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { numericDate, parseDate } from '../../core/people/labels';
import { chf } from './labels';

/** An amount of the flat rate as typed, in francs: for a pupil and for the staff. */
export interface RateDraft {
  price: string;
  staff: string;
}

/** The lunch settings as the form holds them: the amounts as typed, in francs. */
export interface SettingsDraft {
  price: string;
  staffPrice: string;
  cutoff: string;
  periods: readonly MealPeriod[];
  costCentre: string;
  sites: readonly MealSite[];
  /** From when the prices and weekdays hold, as typed; empty for the next open day. */
  from: string;
  weekdaysBy: MealWeekdaysBy;
  mode: MealBillingMode;
  /** The flat rate for 0 (a single meal without a subscription) to 5 weekdays. */
  rates: readonly RateDraft[];
  /** The first day of the month from which the billing holds ("01.02.2027"); empty for the next one. */
  billingFrom: string;
  /** The version the form was opened with. */
  version: bigint;
}

/** What is wrong, by field. */
export type SettingsErrors = Partial<
  Record<'price' | 'staffPrice' | 'cutoff' | 'periods' | 'costCentre' | 'from' | 'rates', I18nKey>
>;

/** "9.50" (also "9,5" or "9") as Rappen; undefined for no amount, a negative one or one that is no multiple of 5 Rappen. */
export const parseChf = (text: string): bigint | undefined => parseAmount(text, 100_000);

function parseAmount(text: string, maxRappen: number): bigint | undefined {
  const m = /^\s*(\d{1,5})(?:[.,](\d{1,2}))?\s*$/.exec(text);
  if (!m) return undefined;
  const rappen = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
  return rappen % 5 === 0 && rappen <= maxRappen ? BigInt(rappen) : undefined;
}

export function draftOf(s: MealSettings): SettingsDraft {
  const amount = (rappen: bigint) => chf(rappen).replace('CHF ', '');
  return {
    price: amount(s.priceRappen),
    staffPrice: amount(s.staffPriceRappen),
    cutoff: s.cutoff,
    periods: s.periods,
    costCentre: s.costCentre,
    sites: s.sites,
    from: numericDate(s.validFrom),
    weekdaysBy: s.weekdaysBy,
    mode: s.billing?.mode ?? MealBillingMode.MEAL_BILLING_MODE_PER_MEAL,
    rates: [0, 1, 2, 3, 4, 5].map((n) => {
      const rate = s.billing?.rates.find((r) => r.weekdays === n);
      return rate
        ? { price: amount(rate.priceRappen), staff: amount(rate.staffPriceRappen) }
        : { price: '', staff: '' };
    }),
    billingFrom: numericDate(s.billing?.validFrom),
    version: s.version,
  };
}

/** The most a month may cost: CHF 10000. */
const MAX_RATE = 1_000_000;

/** The billing of the form; undefined while an amount of the flat rate cannot be read. */
function billingOf(d: SettingsDraft): MealBilling | undefined {
  if (d.mode !== MealBillingMode.MEAL_BILLING_MODE_FLAT) return { mode: d.mode, rates: [], validFrom: undefined };
  const rates = d.rates.flatMap(({ price, staff }, weekdays) => {
    const [priceRappen, staffPriceRappen] = [parseAmount(price, MAX_RATE), parseAmount(staff, MAX_RATE)];
    return priceRappen === undefined || staffPriceRappen === undefined
      ? []
      : [{ weekdays, priceRappen, staffPriceRappen }];
  });
  return rates.length === d.rates.length ? { mode: d.mode, rates, validFrom: undefined } : undefined;
}

/** The settings to save, or what is wrong with the form. */
export function checkDraft(d: SettingsDraft): {
  settings?: MealSettings;
  validFrom?: LocalDate;
  billingFrom?: LocalDate;
  errors: SettingsErrors;
} {
  const errors: SettingsErrors = {};
  const priceRappen = parseChf(d.price);
  const staffPriceRappen = parseChf(d.staffPrice);
  const cutoff = d.cutoff.trim().padStart(5, '0');
  const costCentre = d.costCentre.trim();
  if (priceRappen === undefined) errors.price = 'meals.set.error.price';
  if (staffPriceRappen === undefined) errors.staffPrice = 'meals.set.error.price';
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(cutoff)) errors.cutoff = 'meals.set.error.cutoff';
  if (d.periods.length === 0) errors.periods = 'meals.set.error.periods';
  if (!costCentre) errors.costCentre = 'meals.set.error.costCentre';
  const billing = billingOf(d);
  if (!billing) errors.rates = 'meals.set.error.rates';
  const validFrom = parseDate(d.from);
  if (d.from.trim() && !validFrom) errors.from = 'meals.error.day';
  if (priceRappen === undefined || staffPriceRappen === undefined || Object.keys(errors).length > 0) return { errors };
  return {
    settings: {
      priceRappen,
      staffPriceRappen,
      cutoff,
      periods: [...d.periods],
      costCentre,
      sites: [...d.sites],
      validFrom: undefined,
      version: d.version,
      weekdaysBy: d.weekdaysBy,
      billing,
      nextMonth: undefined,
    },
    validFrom,
    billingFrom: parseDate(d.billingFrom),
    errors,
  };
}

/** The list with the value added, or without it when it was there, in ascending order. */
export function toggled<T extends number>(list: readonly T[], value: T): T[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value].sort((a, b) => a - b);
}
