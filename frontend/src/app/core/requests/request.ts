import {
  AnswerChange,
  AnswerValue,
  OverrideRequest,
  OverrideStatus,
  OwnerRole,
} from '../../../gen/schulkern/core/v1/override';
import { weekdayName } from '../format/weekdays';
import type { I18n, I18nKey } from '../i18n/i18n';
import { numericDate } from '../people/labels';

const PARTS: Readonly<Record<string, I18nKey>> = {
  DAY: 'requests.part.DAY',
  AM: 'requests.part.AM',
  PM: 'requests.part.PM',
};

/** The days of an absence, "2026-11-16|2026-11-16|PM", as "Mo, 16.11.2026, Nachmittag". */
export function daysText(i18n: Pick<I18n, 't'> & { locale?: () => string }, subject: string): string {
  const [first = '', last = '', part = ''] = subject.split('|');
  const day = (iso: string) => {
    const [year = 1970, month = 1, date = 1] = iso.split('-').map(Number);
    const weekday = new Date(Date.UTC(year, month - 1, date)).getUTCDay() || 7;
    return `${weekdayName(weekday, i18n.locale?.() ?? 'de-CH', 'short')}, ${numericDate({ year, month, day: date })}`;
  };
  const span = first === last ? day(first) : i18n.t('requests.span', { first: day(first), last: day(last) });
  return `${span}, ${i18n.t(PARTS[part] ?? 'requests.part.DAY')}`;
}

const REASONS: Readonly<Record<string, I18nKey>> = {
  ILLNESS: 'requests.reason.ILLNESS',
  APPOINTMENT: 'requests.reason.APPOINTMENT',
  FAMILY: 'requests.reason.FAMILY',
};

/** What the owner has to know to decide: for an absence why, and the note of the family. */
export function factsText(i18n: I18n, r: OverrideRequest): string {
  const [builtin = '', label = '', note = ''] = r.facts;
  const key = REASONS[builtin];
  const why = label || (key ? i18n.t(key) : '');
  return [why, note && `«${note}»`].filter(Boolean).join(' · ');
}

/** The days of an absence request on which the child is absent already, by another report for one; empty for none. */
export function absentText(i18n: I18n, r: OverrideRequest): string {
  return openDays(i18n, r, 3);
}

/** The school days of an absence request on which the child does not come anyway; empty for none. */
export function freeText(i18n: I18n, r: OverrideRequest): string {
  return openDays(i18n, r, 4);
}

function openDays(i18n: I18n, r: OverrideRequest, fact: number): string {
  const days = r.kind.startsWith('absences.') && isOpen(r) ? (r.facts[fact] ?? '') : '';
  return days
    .split(';')
    .filter(Boolean)
    .map((d) => daysText(i18n, d))
    .join(' · ');
}

/** The other open reports of absences of the same child: each one is decided on its own. */
export function siblings(list: readonly OverrideRequest[], r: OverrideRequest): OverrideRequest[] {
  if (!r.kind.startsWith('absences.')) return [];
  return list.filter(
    (o) => o.id !== r.id && o.kind.startsWith('absences.') && o.studentId === r.studentId && isOpen(o),
  );
}

/** The open reports that are about days of this one too, a morning and an afternoon apart. */
export function sameDays(list: readonly OverrideRequest[], r: OverrideRequest): OverrideRequest[] {
  const [first = '', last = '', part = ''] = r.subject.split('|');
  return siblings(list, r).filter((o) => {
    const [from = '', to = '', half = ''] = o.subject.split('|');
    return isOpen(r) && from <= last && to >= first && (half === part || half === 'DAY' || part === 'DAY');
  });
}

/** The list with the open reports of one child side by side, where the first of them stands. */
export function grouped(list: readonly OverrideRequest[]): OverrideRequest[] {
  const out: OverrideRequest[] = [];
  for (const r of list) if (!out.includes(r)) out.push(r, ...(isOpen(r) ? siblings(list, r) : []));
  return out;
}

/** Whether whoever asked never learns the decision (a report of a guardian whom a pickup restriction names). */
export function silent(r: OverrideRequest): boolean {
  return r.kind === 'absences.restricted';
}

/** What a request asks for, in one sentence: who wants what for whom. */
export function whatText(i18n: I18n, r: OverrideRequest): string {
  const absence = r.kind === 'absences.past' || r.kind === 'absences.restricted';
  const params = {
    requester: r.requesterName,
    student: r.studentName,
    module: absence ? daysText(i18n, r.subject) : r.subject,
  };
  switch (r.kind) {
    case 'epochs.withdraw':
      return i18n.t(r.self ? 'requests.what.withdrawSelf' : 'requests.what.withdraw', params);
    case 'epochs.enrol_over_maximum':
      return i18n.t('requests.what.over', params);
    case 'epochs.cancel_offering':
      return i18n.t('requests.what.cancel', params);
    case 'comm.late_registration':
      if (r.countAfter === r.countBefore) return i18n.t('requests.what.late', params);
      return i18n.t(r.countAfter > r.countBefore ? 'requests.what.lateOn' : 'requests.what.lateOff', params);
    case 'absences.past':
      return i18n.t('requests.what.absence', params);
    case 'absences.restricted':
      return i18n.t('requests.what.restricted', params);
    default:
      return i18n.t('requests.what.unknown', params);
  }
}

/** The kind of request as a short title. */
export function kindText(i18n: I18n, r: OverrideRequest): string {
  switch (r.kind) {
    case 'epochs.enrol_over_maximum':
      return i18n.t('requests.kind.over');
    case 'epochs.cancel_offering':
      return i18n.t('requests.kind.cancel');
    case 'comm.late_registration':
      return i18n.t('requests.kind.late');
    case 'absences.past':
      return i18n.t('requests.kind.absence');
    case 'absences.restricted':
      return i18n.t('requests.kind.restricted');
    default:
      return i18n.t('requests.kind.withdraw');
  }
}

/** The owner of the rule: "Coach Lukas Meier", "Lehrperson Simon Hunziker", else the school admin. */
export function ownerText(i18n: I18n, role: OwnerRole, names: readonly string[]): string {
  const name = names.join(', ');
  switch (role) {
    case OwnerRole.OWNER_ROLE_COACH:
      return i18n.t('requests.owner.coach', { name });
    case OwnerRole.OWNER_ROLE_TEACHER:
      return i18n.t('requests.owner.teacher', { name });
    // An author who left has no name here: the school admin decides.
    case OwnerRole.OWNER_ROLE_AUTHOR:
      return name ? i18n.t('requests.owner.author', { name }) : i18n.t('requests.owner.admin');
    case OwnerRole.OWNER_ROLE_OFFICE:
      return i18n.t('requests.owner.office', { name });
    default:
      return i18n.t('requests.owner.admin');
  }
}

/** The warning of a rule the command ran into, as the school names it. */
export function warningText(i18n: I18n, code: string): string {
  switch (code) {
    case 'WINDOW_CLOSED':
    case 'CAPACITY':
    case 'HAS_ENROLMENTS':
    case 'REGISTRATION_CLOSED':
    case 'PAST_DATE':
    case 'PICKUP_RESTRICTION':
      return i18n.t(`requests.warn.${code}`);
    default:
      return code;
  }
}

/** The effect of an open request: "Robotik-Labor: 9 statt 8 Teilnehmende"; empty for one that has no counts. */
export function effectText(i18n: I18n, r: OverrideRequest): string {
  if (r.status !== OverrideStatus.OVERRIDE_STATUS_PENDING || r.countBefore === r.countAfter) return '';
  return i18n.t('requests.effect', { module: r.subject, before: r.countBefore, after: r.countAfter });
}

/** What the request changes in an answer: "Braucht Regenstiefel der Schule?: Ja → Nein"; "–" is no answer. */
export function answerText(i18n: I18n, a: AnswerChange): string {
  const value = (v: AnswerValue) => {
    if (v === AnswerValue.ANSWER_VALUE_YES) return i18n.t('requests.yes');
    return v === AnswerValue.ANSWER_VALUE_NO ? i18n.t('requests.no') : '–';
  };
  return `${a.question}: ${value(a.before)} → ${value(a.after)}`;
}

/** Whether the request is waiting for a decision. */
export function isOpen(r: OverrideRequest): boolean {
  return r.status === OverrideStatus.OVERRIDE_STATUS_PENDING;
}
