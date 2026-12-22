import { GetOfferingInfoResponse, EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { WeekTexts } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18nKey } from '../../../core/i18n/i18n';

/** The texts of a week of the programme in the order of the form, with the label each has. */
const WEEK_ROWS: readonly { field: keyof WeekTexts; label: I18nKey }[] = [
  { field: 'topic', label: 'modules.weeks.topic' },
  { field: 'input', label: 'modules.weeks.input' },
  { field: 'tasks', label: 'modules.weeks.tasks' },
  { field: 'handIn', label: 'modules.weeks.handIn' },
  { field: 'timeNeeded', label: 'modules.weeks.time' },
];

/** The filled texts of a week with their labels; an empty text is not listed. */
export function weekRows(texts: WeekTexts | undefined): { label: I18nKey; text: string }[] {
  if (!texts) return [];
  return WEEK_ROWS.flatMap((r) => (texts[r.field] ? [{ label: r.label, text: texts[r.field] as string }] : []));
}

/** What the plan says about the window of the offering: it is in the plan, free or held by another choice. */
export type PlanLine = 'in' | 'free' | 'clash';

export function planLine(info: Pick<GetOfferingInfoResponse, 'enrolment' | 'clashWith'>): PlanLine {
  if (info.enrolment) return 'in';
  return info.clashWith.length > 0 ? 'clash' : 'free';
}

/** The action of the page: enrol, ask for a place, or enrol anyway with a warning (the sheet); none while the student is in it or choosing is closed. */
export type Action = 'enrol' | 'ask' | 'warn' | '';

export function actionOf(info: GetOfferingInfoResponse, canPick: boolean): Action {
  if (!canPick || info.enrolment || info.rejected) return '';
  if (info.warnings.length > 0) return 'warn';
  return (info.offering?.fields?.maxParticipants ?? 0) > 0 ? 'ask' : 'enrol';
}

/** The state chip of the student's enrolment. */
export function stateOf(status: EnrolmentStatus | undefined): 'in' | 'asked' | 'waiting' | 'waitlisted' | '' {
  switch (status) {
    case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
      return 'waitlisted';
    case EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED:
      return 'in';
    case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
      return 'asked';
    case EnrolmentStatus.ENROLMENT_STATUS_PENDING:
      return 'waiting';
    default:
      return '';
  }
}

/** What the page says about a replacement that was picked after an enrolment was taken back (issue #429). */
export function replacedKey(status: EnrolmentStatus | undefined): I18nKey {
  switch (status) {
    case EnrolmentStatus.ENROLMENT_STATUS_PENDING:
      return 'plan.info.replace.pending';
    case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
      return 'plan.info.replace.asked';
    case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
      return 'plan.info.replace.waitlisted';
    default:
      return 'plan.info.replace.done';
  }
}
