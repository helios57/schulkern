import { GrpcError } from 'nggorpc';
import {
  QuietHours,
  Recipient,
  RecipientKind,
  TeacherPart,
  ThreadClosed,
  ThreadRow,
} from '../../../gen/schulkern/comm/v1/messages';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { zurichTime } from '../../core/format/zurich-time';
import type { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate, zurichDay } from '../../core/people/labels';
import { weekday } from './labels';

const PARTS: Readonly<Record<number, I18nKey>> = {
  [TeacherPart.TEACHER_PART_CLASS]: 'comm.msg.part.class',
  [TeacherPart.TEACHER_PART_COACH]: 'comm.msg.part.coach',
  [TeacherPart.TEACHER_PART_SUBJECT]: 'comm.msg.part.subject',
};

const PLACES: Readonly<Record<number, I18nKey>> = {
  [RecipientKind.RECIPIENT_KIND_OFFICE]: 'shell.role.SECRETARY',
  [RecipientKind.RECIPIENT_KIND_FINANCE]: 'shell.role.FINANCE_ADMIN',
};

/** Why nobody would read another message, with the way forward. */
export const CLOSED: Readonly<Record<number, I18nKey>> = {
  [ThreadClosed.THREAD_CLOSED_TEACHER]: 'comm.msg.closed.teacher',
  [ThreadClosed.THREAD_CLOSED_DUTY]: 'comm.msg.closed.duty',
  [ThreadClosed.THREAD_CLOSED_FAMILY]: 'comm.msg.closed.family',
};

/** What is said about a message that arrives later. Each is a whole sentence per case, because a preposition before "tomorrow" is no sentence in every language. */
type Later = 'msg.quiet' | 'msg.held' | 'msg.held.away' | 'msg.away.waits' | 'msg.away.later';

/** The sentence with "today at 07:30", "tomorrow at 07:30" or "on Monday, 28.09.2026, at 07:30", seen from the school's today. */
export function laterText(
  i18n: I18n,
  text: Later,
  at: Date,
  today: LocalDate | undefined,
  params: Record<string, string>,
): string {
  const day = parseDate(zurichDay(at));
  const ahead =
    day && today
      ? (Date.UTC(day.year, day.month - 1, day.day) - Date.UTC(today.year, today.month - 1, today.day)) / 86_400_000
      : -1;
  const when = ahead === 0 ? 'today' : ahead === 1 ? 'tomorrow' : 'on';
  return i18n.t(`comm.${text}.${when}`, {
    ...params,
    time: zurichTime(at.toISOString()),
    day: `${weekday(day, i18n.locale(), true)}, ${numericDate(day)}`,
  });
}

/** The other side of a conversation: a name, or the office or finance in the reader's language. */
export function sideName(i18n: I18n, kind: RecipientKind, name: string): string {
  const place = PLACES[kind];
  return place ? i18n.t(place) : name;
}

export const withName = (i18n: I18n, r: ThreadRow) => sideName(i18n, r.withKind, r.with);

/** "Lukas Meier (Klassenlehrperson, Coach)", "Hort (im Dienst bis 18:30)". */
export function recipientName(i18n: I18n, r: Recipient): string {
  const name = sideName(i18n, r.kind, r.name);
  if (r.kind === RecipientKind.RECIPIENT_KIND_DUTY)
    return i18n.t('comm.msg.duty', { name, time: r.dutyUntil ? zurichTime(r.dutyUntil.toISOString()) : '' });
  if (r.parts.length === 0) return name;
  return `${name} (${r.parts.map((p) => i18n.t(PARTS[p] ?? 'comm.msg.part.subject')).join(', ')})`;
}

/**
 * Who gets the message, and when: "Lukas Meier ist bis 12.11.2026 abwesend. Ruth Ammann liest und antwortet.", "Ruth Ammann hat Ruhezeit und
 * erhält die Nachricht morgen um 07:30.", or, while nobody can read for the teacher, when her stand-in or she herself gets it; '' when the
 * teacher has it at once.
 */
export function arrivalNote(i18n: I18n, r: Recipient, today: LocalDate | undefined): string {
  const names = { name: r.name, deputy: r.deputy, last: numericDate(r.awayUntil) };
  if (r.waits && r.quietUntil)
    return laterText(i18n, r.deputy ? 'msg.away.later' : 'msg.away.waits', r.quietUntil, today, names);
  const notes: string[] = [];
  if (r.deputy) notes.push(i18n.t('comm.msg.away', { name: r.name, day: names.last, deputy: r.deputy }));
  if (r.quietUntil) notes.push(laterText(i18n, 'msg.quiet', r.quietUntil, today, { name: r.deputy || r.name }));
  return notes.join(' ');
}

/** "Ruth Ammann", or "Ruth Ammann, vertreten durch Petra Lang". */
export function readerName(i18n: I18n, r: Recipient): string {
  return r.deputy ? i18n.t('comm.msg.deputyOf', { name: r.name, deputy: r.deputy }) : r.name;
}

/** The school's words with the last day and the name of the delegate; what is not known yet keeps its placeholder. */
export function fillReply(text: string, last: string, delegate: string): string {
  return text
    .split('{Datum}')
    .join(last.trim() || '{Datum}')
    .split('{Vertretung}')
    .join(delegate || '{Vertretung}');
}

/** "Mo–Fr 17:30–07:30 und das ganze Wochenende". */
export function quietText(i18n: I18n, q: QuietHours): string {
  const hours = `${q.from}–${q.until}`;
  if (q.from) return i18n.t(q.weekend ? 'comm.quiet.both' : 'comm.quiet.nights', { hours });
  return i18n.t(q.weekend ? 'comm.quiet.weekend' : 'comm.quiet.none');
}

/** The quiet hours of a form; undefined when they are not complete: both times or none, and not the same. */
export function parseQuiet(from: string, until: string, weekend: boolean): QuietHours | undefined {
  const time = (text: string) => {
    const m = /^(\d{1,2})[:.](\d{2})$/.exec(text.trim());
    return m && Number(m[1]) < 24 && Number(m[2]) < 60 ? `${m[1]!.padStart(2, '0')}:${m[2]}` : undefined;
  };
  if (from.trim() === '' && until.trim() === '') return { from: '', until: '', weekend };
  const [a, b] = [time(from), time(until)];
  return a && b && a !== b ? { from: a, until: b, weekend } : undefined;
}

/** What the server says when it stores nothing. */
const REFUSED: Readonly<Record<string, I18nKey>> = {
  text: 'comm.msg.error.text',
  topic: 'comm.msg.error.topic',
  attachments: 'comm.error.attachments',
  recipient: 'comm.msg.error.recipient',
  student: 'comm.msg.error.recipient',
  co_teacher_id: 'comm.msg.error.recipient',
  teacher_gone: 'comm.msg.closed.teacher',
  duty_over: 'comm.msg.closed.duty',
  family_gone: 'comm.msg.closed.family',
};

/** Why a message was not sent; without an answer nobody knows, and a second click sends it only once. */
export function refused(error: unknown): I18nKey {
  return (error instanceof GrpcError && REFUSED[error.message]) || 'comm.msg.error.unsure';
}
