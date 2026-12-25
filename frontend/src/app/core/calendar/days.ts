import type { LocalDate } from '../../../gen/schulkern/common/v1/types';

/** Days as the calendar counts them: in UTC, so no time zone and no clock of the device moves them. */
const utc = (d: LocalDate) => Date.UTC(d.year, d.month - 1, d.day);

/** The day that is `n` days after `d`. */
export function plusDays(d: LocalDate, n: number): LocalDate {
  const at = new Date(utc(d) + n * 86_400_000);
  return { year: at.getUTCFullYear(), month: at.getUTCMonth() + 1, day: at.getUTCDate() };
}

/** The same day `n` months later, the last of the month when that one is shorter. */
export function plusMonths(d: LocalDate, n: number): LocalDate {
  const first = new Date(Date.UTC(d.year, d.month - 1 + n, 1));
  const [year, month] = [first.getUTCFullYear(), first.getUTCMonth() + 1];
  return { year, month, day: Math.min(d.day, new Date(Date.UTC(year, month, 0)).getUTCDate()) };
}

/** 0 for Monday to 6 for Sunday. */
export function weekday(d: LocalDate): number {
  return (new Date(utc(d)).getUTCDay() + 6) % 7;
}

export function sameDay(a: LocalDate | undefined, b: LocalDate | undefined): boolean {
  return !!a && !!b && utc(a) === utc(b);
}

/** Whether the day lies before another one. */
export function before(a: LocalDate, b: LocalDate): boolean {
  return utc(a) < utc(b);
}

/** The weeks of the month of a day, from Monday to Sunday, with the days of the months beside it that fill the first and the last one. */
export function weeksOf(d: LocalDate): LocalDate[][] {
  const first = { ...d, day: 1 };
  const start = plusDays(first, -weekday(first));
  const weeks: LocalDate[][] = [];
  for (let at = start; weeks.length === 0 || at.month === d.month; at = plusDays(at, 7))
    weeks.push([0, 1, 2, 3, 4, 5, 6].map((n) => plusDays(at, n)));
  return weeks;
}

/** What a date field holds: "2026-11-02" (type="date") or "02.11.2026". */
export function readField(text: string): LocalDate | undefined {
  const iso = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text.trim());
  const swiss = /^(\d{1,2})\.(\d{1,2})\.(\d{4})$/.exec(text.trim());
  const [year, month, day] = iso ? [iso[1], iso[2], iso[3]] : swiss ? [swiss[3], swiss[2], swiss[1]] : [];
  const d = { year: Number(year), month: Number(month), day: Number(day) };
  return year && sameDay(plusDays(d, 0), d) && d.month <= 12 && plusDays(d, 0).month === d.month ? d : undefined;
}

/** A day as the field writes it. */
export function writeField(d: LocalDate, iso: boolean): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return iso ? `${d.year}-${two(d.month)}-${two(d.day)}` : `${two(d.day)}.${two(d.month)}.${d.year}`;
}
