import type { PickupRestriction } from '../../../gen/schulkern/core/v1/pickup';
import type { I18n } from '../i18n/i18n';
import { numericDate } from '../people/labels';

/** The days of a restriction: "18.09.2026 bis 31.07.2027", "ab 11.01.2027, ohne Ende". */
export function restrictionDays(i18n: Pick<I18n, 't'>, r: Pick<PickupRestriction, 'validFrom' | 'validUntil'>): string {
  const from = numericDate(r.validFrom);
  return r.validUntil
    ? i18n.t('family.restriction.range', { from, until: numericDate(r.validUntil) })
    : i18n.t('family.restriction.open', { from });
}

/** "Mael" of "Mael Wyss": how the banner speaks of the child. */
export function firstName(name: string): string {
  return name.split(' ')[0] ?? name;
}
