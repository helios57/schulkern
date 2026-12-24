import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { DayPart, StaffPlaces } from '../../../gen/schulkern/core/v1/staff_plan';
import { Visit, VisitKind } from '../../../gen/schulkern/core/v1/visits';
import type { I18n, I18nKey } from '../i18n/i18n';
import { numericDate, parseDate } from '../people/labels';

type Texts = Pick<I18n, 't' | 'locale'>;

/** The choice of the remark in own words. */
export const OWN_WORDS = '*';

/** The form of a visit, as typed. */
export interface VisitDraft {
  /** Empty for a new visit. */
  id: string;
  version: bigint;
  firstName: string;
  lastName: string;
  day: string;
  siteId: string;
  levelId: string;
  parts: readonly DayPart[];
  eats: boolean;
  /** A kind of the school, OWN_WORDS or empty. */
  kind: string;
  remark: string;
}

export const PARTS: Readonly<Record<number, I18nKey>> = {
  [DayPart.DAY_PART_MORNING]: 'visits.part.1',
  [DayPart.DAY_PART_MIDDAY]: 'visits.part.2',
  [DayPart.DAY_PART_AFTERNOON]: 'visits.part.3',
};

export function visitDraft(v: Visit | undefined, today: LocalDate, places: StaffPlaces | undefined): VisitDraft {
  return {
    id: v?.id ?? '',
    version: v?.version ?? 0n,
    firstName: v?.firstName ?? '',
    lastName: v?.lastName ?? '',
    day: numericDate(v?.day ?? today),
    siteId: v?.siteId ?? places?.sites[0]?.id ?? '',
    levelId: v?.levelId ?? '',
    parts: v?.parts ?? [DayPart.DAY_PART_MORNING],
    eats: v?.eats ?? false,
    kind: v?.kindId || (v?.remark ? OWN_WORDS : ''),
    remark: v?.remark ?? '',
  };
}

export interface VisitErrors {
  firstName?: I18nKey;
  lastName?: I18nKey;
  day?: I18nKey;
  parts?: I18nKey;
  remark?: I18nKey;
}

const number = (d: LocalDate) => d.year * 10_000 + d.month * 100 + d.day;

/** What is wrong with the form, or the visit to save. */
export function checkVisit(d: VisitDraft, today: LocalDate): { errors: VisitErrors; visit?: Visit } {
  const day = parseDate(d.day);
  const errors: VisitErrors = {
    ...(d.firstName.trim() ? {} : { firstName: 'visits.error.name' as const }),
    ...(d.lastName.trim() ? {} : { lastName: 'visits.error.name' as const }),
    ...(day && number(day) >= number(today) ? {} : { day: 'visits.error.day' as const }),
    ...(d.parts.length ? {} : { parts: 'visits.error.parts' as const }),
    ...(d.kind === OWN_WORDS && !d.remark.trim() ? { remark: 'visits.error.remark' as const } : {}),
  };
  if (Object.keys(errors).length > 0) return { errors };
  return {
    errors,
    visit: {
      id: d.id,
      version: d.version,
      firstName: d.firstName.trim(),
      lastName: d.lastName.trim(),
      day,
      siteId: d.siteId,
      levelId: d.levelId,
      parts: [...d.parts].sort((a, b) => a - b),
      eats: d.eats,
      kindId: d.kind === OWN_WORDS ? '' : d.kind,
      remark: d.kind === OWN_WORDS ? d.remark.trim() : '',
    },
  };
}

/** "Vormittag und Mittag, Schnuppern, isst mit". */
export function whenText(i18n: Texts, v: Visit, kinds: readonly VisitKind[]): string {
  const parts = new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(
    v.parts.map((p) => i18n.t(PARTS[p]!)),
  );
  const about = v.remark || kinds.find((k) => k.id === v.kindId)?.name;
  return [parts, about, v.eats && i18n.t('visits.eats.short')].filter((t) => !!t).join(', ');
}

/** "Lernwil, ganzer Standort"; a school with neither sites nor levels has no word for it. */
export function whereText(i18n: Texts, v: Visit, places: StaffPlaces | undefined): string {
  const site = places?.sites.find((s) => s.id === v.siteId)?.name;
  const level = places?.levels.find((l) => l.id === v.levelId)?.name;
  return [site, level ?? (site || places?.levels.length ? i18n.t('visits.wholeSite') : '')]
    .filter((t) => !!t)
    .join(', ');
}
