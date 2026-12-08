/**
 * Times of day as the school reads them: 24 hours, Europe/Zurich, in every locale
 * (FRONTEND-AND-UX §4). The instant comes from the server; the device's own time zone plays no part.
 */
const TIME = new Intl.DateTimeFormat('de-CH', {
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
  timeZone: 'Europe/Zurich',
});

/** "14:03" for an instant in RFC 3339, e.g. "2027-01-11T14:03:27+01:00". */
export function zurichTime(instant: string): string {
  return TIME.format(new Date(instant));
}

const DAY = new Intl.DateTimeFormat('de-CH', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  timeZone: 'Europe/Zurich',
});

/** "18.01.2027" for an instant in RFC 3339: the day in Zurich, dd.MM.yyyy in every locale. */
export function zurichDay(instant: string): string {
  return DAY.format(new Date(instant));
}
