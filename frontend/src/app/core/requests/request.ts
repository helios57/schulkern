import {
  AnswerChange,
  AnswerValue,
  OverrideRequest,
  OverrideStatus,
  OwnerRole,
} from '../../../gen/schulkern/core/v1/override';
import type { I18n } from '../i18n/i18n';

/** What a request asks for, in one sentence: who wants what for whom. */
export function whatText(i18n: I18n, r: OverrideRequest): string {
  const params = { requester: r.requesterName, student: r.studentName, module: r.subject };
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
