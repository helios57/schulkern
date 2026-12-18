import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import type { ReflectionWeek } from '../../../../gen/schulkern/epochs/v1/completions';
import { date } from '../teacher/offering-labels';

/** The key of the epoch reflection among the weeks. */
export const epochKey = 'epoch';

/** The key of a week by its Monday: "2026-11-09". */
export function weekKey(d: LocalDate | undefined): string {
  if (!d) return epochKey;
  const two = (n: number) => String(n).padStart(2, '0');
  return `${d.year}-${two(d.month)}-${two(d.day)}`;
}

/** The key as a date: "2026-11-09" to the day, for the date field. */
export function parseDay(text: string): LocalDate | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text);
  return m ? { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) } : undefined;
}

/** "09.–13.11." within a month, "30.11.–04.12." across two. */
export function weekRange(from: LocalDate | undefined, to: LocalDate | undefined): string {
  if (!from || !to) return '';
  const a = date(from, false);
  const b = date(to, false);
  return from.month === to.month ? `${a.slice(0, 3)}–${b}` : `${a}–${b}`;
}

/** The week to open: the one that holds today, else the first week before the epoch starts, else the last one. */
export function initialWeek(weeks: readonly ReflectionWeek[], today: LocalDate | undefined): string {
  if (weeks.length === 0) return '';
  if (!today) return weekKey(weeks[0].weekStart);
  const now = weekKey(today);
  const hit = weeks.find((w) => weekKey(w.weekStart) <= now && now <= weekKey(w.weekEnd));
  if (hit) return weekKey(hit.weekStart);
  // A weekend after a Friday belongs to the week that just ended.
  const past = weeks.filter((w) => weekKey(w.weekStart) <= now);
  return weekKey((past.length > 0 ? past[past.length - 1] : weeks[0]).weekStart);
}

/** "2 h 5 min", "45 min", "1 h": minutes as a person reads them. */
export function duration(minutes: number): string {
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return [h > 0 ? `${h} h` : '', m > 0 || h === 0 ? `${m} min` : ''].filter(Boolean).join(' ');
}
