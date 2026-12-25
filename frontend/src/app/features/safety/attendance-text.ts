import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import {
  AttendanceGroup,
  AttendancePerson,
  AttendancePhase,
  GetAttendanceResponse,
} from '../../../gen/schulkern/safety/v1/attendance';
import { AttendanceNote } from '../../../gen/schulkern/safety/v1/attendance_types';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';

type Texts = Pick<I18n, 't' | 'locale'>;

/** The parts of a day by their name. */
export const PARTS: Readonly<Record<number, I18nKey>> = {
  [DayPart.DAY_PART_MORNING]: 'attendance.part.1',
  [DayPart.DAY_PART_MIDDAY]: 'attendance.part.2',
  [DayPart.DAY_PART_AFTERNOON]: 'attendance.part.3',
};

const utc = (d: LocalDate) => new Date(Date.UTC(d.year, d.month - 1, d.day));

/** "Dienstag, 12.01.2027". */
export function dayText(day: LocalDate, locale: string): string {
  const weekday = new Intl.DateTimeFormat(locale === 'en' ? 'en-CH' : locale, { weekday: 'long', timeZone: 'utc' });
  return `${weekday.format(utc(day))}, ${numericDate(day)}`;
}

/** The Monday of the week of a day, on a weekend the next one: what somebody prints for the folder is the week to come. */
export function folderWeek(day: LocalDate): LocalDate {
  const at = utc(day);
  const weekday = at.getUTCDay();
  at.setUTCDate(at.getUTCDate() + (weekday === 0 ? 1 : weekday === 6 ? 2 : 1 - weekday));
  return { year: at.getUTCFullYear(), month: at.getUTCMonth() + 1, day: at.getUTCDate() };
}

/** "Lernwil, Dienstag, 12.01.2027, Nachmittag"; outside the school day the time stands in place of the part. */
export function titleOf(i18n: Texts, a: GetAttendanceResponse): string {
  const part = PARTS[a.part];
  const outside = a.now && a.phase !== AttendancePhase.ATTENDANCE_PHASE_DURING;
  return [a.site?.name, a.day && dayText(a.day, i18n.locale()), a.school && (outside ? a.clock : part && i18n.t(part))]
    .filter((t) => !!t)
    .join(', ');
}

/** How many children, adults and visitors stand in the groups. */
export function countOf(groups: readonly AttendanceGroup[]): { children: number; adults: number; visits: number } {
  const out = { children: 0, adults: 0, visits: 0 };
  for (const g of groups) {
    for (const p of g.people) {
      if (g.visits) out.visits++;
      else if (p.adult) out.adults++;
      else out.children++;
    }
  }
  return out;
}

const plural = (i18n: Texts, n: number, what: 'person' | 'child' | 'adult' | 'visit') =>
  i18n.t(`attendance.${what}.${n === 1 ? 'one' : 'other'}`, { n });

/** "24 Personen". */
export function peopleText(i18n: Texts, groups: readonly AttendanceGroup[]): string {
  const { children, adults, visits } = countOf(groups);
  return plural(i18n, children + adults + visits, 'person');
}

/** "21 Kinder und 3 Erwachsene"; whoever is not there is not named. */
export function splitText(i18n: Texts, groups: readonly AttendanceGroup[]): string {
  const { children, adults, visits } = countOf(groups);
  const parts = [
    children && plural(i18n, children, 'child'),
    adults && plural(i18n, adults, 'adult'),
    visits && plural(i18n, visits, 'visit'),
  ].filter((t) => typeof t === 'string');
  return new Intl.ListFormat(i18n.locale(), { type: 'conjunction' }).format(parts);
}

/** What stands beside a name: "bis 14:30", "in Lernwil bis 15:00", "auf einem Ausflug"; empty for nothing. now: the list is about this moment. */
export function noteText(
  i18n: Texts,
  p: Pick<AttendancePerson, 'note' | 'site' | 'from' | 'until'>,
  now: boolean,
): string {
  const { from, until } = p;
  switch (p.note) {
    case AttendanceNote.ATTENDANCE_NOTE_PARTLY:
      if (from && until) return i18n.t('attendance.note.here', { times: `${from}–${until}` });
      return from ? i18n.t('attendance.note.from', { time: from }) : i18n.t('attendance.note.until', { time: until });
    case AttendanceNote.ATTENDANCE_NOTE_OTHER_SITE:
      return now
        ? i18n.t('attendance.note.site.until', { site: p.site, time: until })
        : i18n.t('attendance.note.site', { site: p.site, times: `${from}–${until}` });
    case AttendanceNote.ATTENDANCE_NOTE_TRIP:
      return until ? i18n.t('attendance.note.trip.until', { time: until }) : i18n.t('attendance.note.trip');
    case AttendanceNote.ATTENDANCE_NOTE_LATER:
      return i18n.t('attendance.note.later', { time: until });
    case AttendanceNote.ATTENDANCE_NOTE_BETWEEN:
      return i18n.t('attendance.note.away', { times: `${from}–${until}` });
    case AttendanceNote.ATTENDANCE_NOTE_MISSED_MORNING:
      return i18n.t('attendance.note.missed.1');
    case AttendanceNote.ATTENDANCE_NOTE_MISSED_MIDDAY:
      return i18n.t('attendance.note.missed.2');
    default:
      return '';
  }
}
