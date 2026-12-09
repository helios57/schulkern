import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { EnrolmentStanding } from '../../../gen/schulkern/core/v1/people';
import type { I18n, I18nKey } from '../i18n/i18n';
import { numericDate } from './labels';

const pad = (n: number) => String(n).padStart(2, '0');

/** "28.09.–09.10.2026" within a year, "21.12.2026–01.01.2027" across, "05.–09.10.2026" within a month. */
export function range(a: LocalDate | undefined, b: LocalDate | undefined): string {
  if (!a || !b) return '';
  const start =
    a.year === b.year && a.month === b.month
      ? `${pad(a.day)}.`
      : a.year === b.year
        ? `${pad(a.day)}.${pad(a.month)}.`
        : numericDate(a);
  return `${start}–${numericDate(b)}`;
}

/** "Fr, 09.10., 18:00" (with the year "Fr, 09.10.2026, 18:00") of a day and a time ("HH:MM"), the weekday in the reader's language. */
export function dayTime(day: LocalDate | undefined, time: string, locale: string, withYear = false): string {
  if (!day) return '';
  const weekday = new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, { weekday: 'short', timeZone: 'utc' })
    .format(new Date(Date.UTC(day.year, day.month - 1, day.day)))
    .replace(/\.$/, '');
  return `${weekday}, ${pad(day.day)}.${pad(day.month)}.${withYear ? day.year : ''}${time ? `, ${time}` : ''}`;
}

/** One phase of the epoch: its name, its dates and whether it is now. */
export interface Phase {
  n: number;
  name: I18nKey;
  dates: string;
  now: boolean;
}

/** The four phases of the epoch card (UJ-17.S26): enrolment, draw, the running epoch, the closing week. */
export function phases(e: EnrolmentStanding, locale: string): Phase[] {
  const list: Omit<Phase, 'now'>[] = [
    { n: 1, name: 'people.dashboard.epoch.phase.enrol', dates: range(e.enrolmentFirstDay, e.enrolmentLastDay) },
    {
      n: 2,
      name: 'people.dashboard.epoch.phase.draw',
      dates: dayTime(e.enrolmentLastDay, e.enrolmentClosesAt, locale, true),
    },
    { n: 3, name: 'people.dashboard.epoch.phase.run', dates: range(e.firstDay, e.lastDay) },
    { n: 4, name: 'people.dashboard.epoch.phase.closing', dates: range(e.closingFirstDay, e.closingLastDay) },
  ];
  return list.map((p) => ({ ...p, now: p.n === e.phase }));
}

/** The plans of the students that are not confirmed (the dashboard's attention row). */
export function unconfirmed(e: EnrolmentStanding): number {
  return e.students - e.confirmed;
}

/** The share of confirmed plans, 0–100. */
export function share(e: EnrolmentStanding): number {
  return e.students === 0 ? 0 : Math.round((e.confirmed / e.students) * 100);
}

/** The line about the running epoch while the card shows another one (UJ-17.S26); empty when there is none to add. */
export function running(e: EnrolmentStanding, i18n: I18n): string {
  const r = e.running;
  if (!r) return '';
  return i18n.t(r.closingWeek ? 'people.dashboard.epoch.running.closing' : 'people.dashboard.epoch.running.run', {
    n: r.epochNumber,
    range: range(r.firstDay, r.lastDay),
  });
}
