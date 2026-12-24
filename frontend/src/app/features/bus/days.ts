import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

/** Days are compared as "2027-01-11". */
export const iso = (d: LocalDate) => `${d.year}-${String(d.month).padStart(2, '0')}-${String(d.day).padStart(2, '0')}`;

/** The day `n` days after `d`. */
export function plusDays(d: LocalDate, n: number): LocalDate {
  const at = new Date(Date.UTC(d.year, d.month - 1, d.day + n));
  return { year: at.getUTCFullYear(), month: at.getUTCMonth() + 1, day: at.getUTCDate() };
}

/** "Ab 18.01.2027:", "18.01.2027 bis 22.01.2027:", "Bis 22.01.2027:", or nothing for what holds from today without an end. */
export function whenText(
  i18n: Pick<I18n, 't'>,
  span: { fromDay?: LocalDate | undefined; lastDay?: LocalDate | undefined },
  today: LocalDate,
): string {
  const from = numericDate(span.fromDay);
  const last = numericDate(span.lastDay);
  if (from === numericDate(today)) return last ? i18n.t('bus.when.until', { last }) : '';
  return last ? i18n.t('bus.when.between', { from, last }) : i18n.t('bus.when.from', { from });
}
