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
  overlap: 'comm.conferences.error.overlap',
  student_id: 'comm.conferences.error.student',
  day: 'comm.error.day',
  starts_at: 'comm.conferences.error.times',
  minutes: 'comm.conferences.error.minutes',
  guardians: 'comm.conferences.error.guardians',
  stale: 'comm.conferences.error.moved',
  deadline: 'rounds.family.over',
};

/** Why the server refused, in the words of the conferences. */
export function conferenceRefusal(i18n: I18n, error: unknown): string {
  const key = error instanceof GrpcError ? REFUSED[error.message] : undefined;
  return i18n.t(key ?? 'comm.error.other');
}
