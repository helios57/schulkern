/** The school weekdays, Monday to Friday. */
export const WEEKDAYS: readonly number[] = [1, 2, 3, 4, 5];

/** A weekday (1 for Monday) in the page's language: "Montag", or "Mo" when short. */
export function weekdayName(weekday: number, locale: string, style: 'long' | 'short' = 'long'): string {
  // 2024-01-01 was a Monday.
  const name = new Intl.DateTimeFormat(locale, { weekday: style, timeZone: 'utc' }).format(Date.UTC(2024, 0, weekday));
  return style === 'short' ? name.replace(/\.$/, '') : name;
}

/** "Mo, Di, Do" */
export function weekdayList(days: readonly number[], locale: string): string {
  return days.map((d) => weekdayName(d, locale, 'short')).join(', ');
}

/** A time of day as typed ("7:30", "0730", "07.30") as "07:30"; undefined for none that exists. */
export function parseTime(text: string): string | undefined {
  const m = /^\s*(\d{1,2})[:.]?(\d{2})\s*$/.exec(text);
  if (!m || Number(m[1]) > 23 || Number(m[2]) > 59) return undefined;
  return `${m[1]!.padStart(2, '0')}:${m[2]}`;
}
