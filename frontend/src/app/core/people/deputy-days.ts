import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { numericDate } from './labels';

const pad2 = (n: number) => String(n).padStart(2, '0');

/** "02.11." and "13.11.2026": a coach's deputy's first and last day, the first with its year when the years differ (slice 2D.19). */
export function deputyDays(first: LocalDate | undefined, last: LocalDate | undefined): { from: string; to: string } {
  if (!first || !last) return { from: numericDate(first), to: numericDate(last) };
  const from = first.year === last.year ? `${pad2(first.day)}.${pad2(first.month)}.` : numericDate(first);
  return { from, to: numericDate(last) };
}
