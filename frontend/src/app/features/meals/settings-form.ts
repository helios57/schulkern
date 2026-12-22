import { MealPeriod, MealSettings, MealSite } from '../../../gen/schulkern/meals/v1/meals';
import { I18nKey } from '../../core/i18n/i18n';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { numericDate, parseDate } from '../../core/people/labels';
import { chf } from './labels';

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
  /** The version the form was opened with. */
  version: bigint;
}

/** What is wrong, by field. */
export type SettingsErrors = Partial<
  Record<'price' | 'staffPrice' | 'cutoff' | 'periods' | 'costCentre' | 'from', I18nKey>
>;

/** "9.50" (also "9,5" or "9") as Rappen; undefined for no amount, a negative one or one that is no multiple of 5 Rappen. */
export function parseChf(text: string): bigint | undefined {
  const m = /^\s*(\d{1,4})(?:[.,](\d{1,2}))?\s*$/.exec(text);
  if (!m) return undefined;
  const rappen = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
  return rappen % 5 === 0 && rappen <= 100_000 ? BigInt(rappen) : undefined;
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
    version: s.version,
  };
}

/** The settings to save, or what is wrong with the form. */
export function checkDraft(d: SettingsDraft): {
  settings?: MealSettings;
  validFrom?: LocalDate;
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
    },
    validFrom,
    errors,
  };
}

/** The list with the value added, or without it when it was there, in ascending order. */
export function toggled<T extends number>(list: readonly T[], value: T): T[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value].sort((a, b) => a - b);
}
