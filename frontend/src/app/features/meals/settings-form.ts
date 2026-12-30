import { MealBilling, MealSettings, MealSite, MealWeekdaysBy } from '../../../gen/schulkern/meals/v1/meals';
import { I18nKey } from '../../core/i18n/i18n';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { numericDate, parseDate } from '../../core/people/labels';
import { chf } from './labels';

/** An amount of the flat rate as typed, in francs: for a pupil and for the staff. */
export interface RateDraft {
  price: string;
  staff: string;
}

/** The lunch settings as the form holds them. */
export interface SettingsDraft {
  cutoff: string;
  costCentre: string;
  sites: readonly MealSite[];
  /** From when the weekdays hold, as typed; empty for the next open day. */
  from: string;
  weekdaysBy: MealWeekdaysBy;
  /** The flat rate for 0 (a single meal without a subscription) to 5 weekdays. */
  rates: readonly RateDraft[];
  /** The first day of the month from which the amounts hold ("01.02.2027"); empty for the next one. */
  billingFrom: string;
  /** The version the form was opened with. */
  version: bigint;
}

/** What is wrong, by field. */
export type SettingsErrors = Partial<Record<'cutoff' | 'costCentre' | 'from' | 'rates', I18nKey>>;

/** The most a month may cost: CHF 10000. */
const MAX_RAPPEN = 1_000_000;

/** "9.50" (also "9,5" or "9") as Rappen; undefined for no amount, a negative one or one that is no multiple of 5 Rappen. */
export function parseChf(text: string): bigint | undefined {
  const m = /^\s*(\d{1,5})(?:[.,](\d{1,2}))?\s*$/.exec(text);
  if (!m) return undefined;
  const rappen = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
  return rappen % 5 === 0 && rappen <= MAX_RAPPEN ? BigInt(rappen) : undefined;
}

export function draftOf(s: MealSettings): SettingsDraft {
  const amount = (rappen: bigint) => chf(rappen).replace('CHF ', '');
  return {
    cutoff: s.cutoff,
    costCentre: s.costCentre,
    sites: s.sites,
    from: numericDate(s.validFrom),
    weekdaysBy: s.weekdaysBy,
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

/** The amounts of the form; undefined while one of them cannot be read. */
function billingOf(d: SettingsDraft): MealBilling | undefined {
  const rates = d.rates.flatMap(({ price, staff }, weekdays) => {
    const [priceRappen, staffPriceRappen] = [parseChf(price), parseChf(staff)];
    return priceRappen === undefined || staffPriceRappen === undefined
      ? []
      : [{ weekdays, priceRappen, staffPriceRappen }];
  });
  return rates.length === d.rates.length ? { rates, validFrom: undefined } : undefined;
}

/** The settings to save, or what is wrong with the form. */
export function checkDraft(d: SettingsDraft): {
  settings?: MealSettings;
  validFrom?: LocalDate;
  billingFrom?: LocalDate;
  errors: SettingsErrors;
} {
  const errors: SettingsErrors = {};
  const cutoff = d.cutoff.trim().padStart(5, '0');
  const costCentre = d.costCentre.trim();
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(cutoff)) errors.cutoff = 'meals.set.error.cutoff';
  if (!costCentre) errors.costCentre = 'meals.set.error.costCentre';
  const billing = billingOf(d);
  if (!billing) errors.rates = 'meals.set.error.rates';
  const validFrom = parseDate(d.from);
  if (d.from.trim() && !validFrom) errors.from = 'meals.error.day';
  if (Object.keys(errors).length > 0) return { errors };
  return {
    settings: {
      cutoff,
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
