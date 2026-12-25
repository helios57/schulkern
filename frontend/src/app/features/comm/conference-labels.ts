import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { weekday } from './labels';

/** "Mittwoch, 07.10.2026, 16:00". */
export function dayAndTime(x: { day: LocalDate | undefined; startsAt: string }, locale: string): string {
  return `${weekday(x.day, locale)}, ${numericDate(x.day)}, ${x.startsAt}`;
}

const REFUSED: Readonly<Record<string, I18nKey>> = {
  booked: 'comm.conferences.error.booked',
  begun: 'comm.conferences.error.begun',
  removed: 'comm.conferences.error.removed',
  cancelled: 'comm.conferences.error.cancelled',
  taken: 'comm.conferences.error.taken',
  teacher_gone: 'comm.conferences.error.gone',
  no_slots: 'comm.conferences.error.noSlots',
  overlap: 'comm.conferences.error.overlap',
  audience: 'comm.error.audience',
  group_name: 'comm.error.groupName',
  day: 'comm.error.day',
  times: 'comm.conferences.error.times',
  count: 'comm.conferences.error.count',
  minutes: 'comm.conferences.error.minutes',
  pause: 'comm.conferences.error.pause',
  guardians: 'comm.conferences.error.guardians',
  stale: 'comm.conferences.error.moved',
  deadline: 'rounds.family.over',
};

/** Why the server refused, in the words of the conferences. */
export function conferenceRefusal(i18n: I18n, error: unknown): string {
  const key = error instanceof GrpcError ? REFUSED[error.message] : undefined;
  return i18n.t(key ?? 'comm.error.other');
}

/** The times of a new series, "16:00", or an empty list while a value is missing or the day is too short. */
export function slotTimes(first: string | undefined, count: number, minutes: number, pause: number): string[] {
  if (!first || !(count >= 1 && count <= 40) || !(minutes >= 5) || !(pause >= 0)) return [];
  const [h, m] = first.split(':').map(Number) as [number, number];
  const begin = h * 60 + m;
  if (begin + count * minutes + (count - 1) * pause >= 24 * 60) return [];
  const pad = (n: number) => String(n).padStart(2, '0');
  return Array.from({ length: count }, (_, i) => begin + i * (minutes + pause)).map(
    (t) => `${pad(Math.floor(t / 60))}:${pad(t % 60)}`,
  );
}
