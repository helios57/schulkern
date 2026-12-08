import type { LocalDate } from '../../../gen/schulkern/common/v1/types';

/**
 * A calendar day as a heading reads it, in the page's language: "Montag, 11. Januar 2027". The day
 * comes from the server (WhoAmI.today); it is formatted as that day, whatever zone the device is in.
 */
export function longDate(day: LocalDate, locale: string): string {
  // English as in Switzerland: the day before the month.
  return new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    year: 'numeric',
    timeZone: 'utc',
  }).format(new Date(Date.UTC(day.year, day.month - 1, day.day)));
}
