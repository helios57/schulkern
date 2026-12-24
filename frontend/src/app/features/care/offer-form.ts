import { CareOffer, CareOfferKind } from '../../../gen/schulkern/care/v1/offers';
import { parseTime } from '../../core/format/weekdays';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';

/** A group as the form holds it: numbers, times, dates and the price as typed. */
export interface OfferDraft {
  id: string;
  version: bigint;
  name: string;
  holiday: boolean;
  siteId: string;
  days: readonly number[];
  starts: string;
  ends: string;
  places: string;
  price: string;
  first: string;
  last: string;
}

export type OfferErrors = Partial<
  Record<'name' | 'days' | 'starts' | 'ends' | 'places' | 'price' | 'first' | 'last', I18nKey>
>;

/** 2800 Rappen as "28.00". */
export const francs = (rappen: bigint) => `${rappen / 100n}.${String(rappen % 100n).padStart(2, '0')}`;

/** "28", "28.5" or "28,50" as Rappen; undefined for no amount, one over 1000 francs or one that is no multiple of 5 Rappen. */
export function parseFrancs(text: string): bigint | undefined {
  const m = /^\s*(\d{1,4})(?:[.,](\d{1,2}))?\s*$/.exec(text);
  if (!m) return undefined;
  const rappen = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
  return rappen % 5 === 0 && rappen <= 100_000 ? BigInt(rappen) : undefined;
}

export function offerDraft(o?: CareOffer): OfferDraft {
  return {
    id: o?.id ?? '',
    version: o?.version ?? 0n,
    name: o?.name ?? '',
    holiday: o?.kind === CareOfferKind.CARE_OFFER_KIND_HOLIDAY,
    siteId: o?.siteId ?? '',
    days: o?.weekdays ?? [],
    starts: o?.startsAt ?? '',
    ends: o?.endsAt ?? '',
    places: o ? String(o.places) : '',
    price: o ? francs(o.priceRappen) : '',
    first: numericDate(o?.firstDay),
    last: numericDate(o?.lastDay),
  };
}

/** The group to save, or what is wrong with the form. */
export function checkOffer(d: OfferDraft): { offer?: CareOffer; errors: OfferErrors } {
  const errors: OfferErrors = {};
  const startsAt = parseTime(d.starts);
  const endsAt = parseTime(d.ends);
  const places = /^\s*\d{1,3}\s*$/.test(d.places) ? Number(d.places) : 0;
  const priceRappen = parseFrancs(d.price);
  const firstDay = parseDate(d.first);
  const lastDay = parseDate(d.last);
  const order = (x: { year: number; month: number; day: number }) => x.year * 10_000 + x.month * 100 + x.day;
  if (d.name.trim() === '') errors.name = 'care.error.name';
  if (d.days.length === 0) errors.days = 'care.error.days';
  if (!startsAt) errors.starts = 'care.error.time';
  if (!endsAt) errors.ends = 'care.error.time';
  else if (startsAt && endsAt <= startsAt) errors.ends = 'care.error.ends';
  if (places < 1 || places > 500) errors.places = 'care.error.places';
  if (priceRappen === undefined) errors.price = 'care.error.price';
  if (!firstDay && (d.holiday || d.first.trim())) errors.first = 'care.error.day';
  if (!lastDay && (d.holiday || d.last.trim())) errors.last = 'care.error.day';
  else if (firstDay && lastDay && order(lastDay) < order(firstDay)) errors.last = 'care.error.dayOrder';
  if (Object.keys(errors).length > 0) return { errors };
  return {
    errors,
    offer: CareOffer.fromPartial({
      id: d.id,
      version: d.version,
      name: d.name.trim(),
      kind: d.holiday ? CareOfferKind.CARE_OFFER_KIND_HOLIDAY : CareOfferKind.CARE_OFFER_KIND_TERM,
      siteId: d.siteId,
      weekdays: [...d.days],
      startsAt,
      endsAt,
      places,
      priceRappen,
      firstDay,
      lastDay,
    }),
  };
}
