import {
  NotTakenReason,
  TakenChild,
  TakenOffering,
  TakenState,
} from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { DAYS } from '../teacher/offering-labels';

const REASONS: Partial<Record<NotTakenReason, I18nKey>> = {
  [NotTakenReason.NOT_TAKEN_REASON_LEFT]: 'epochs.taken.reason.left',
  [NotTakenReason.NOT_TAKEN_REASON_OTHER_GRID]: 'epochs.taken.reason.grid',
  [NotTakenReason.NOT_TAKEN_REASON_GRADE]: 'epochs.taken.reason.grade',
  [NotTakenReason.NOT_TAKEN_REASON_CLASH]: 'epochs.taken.reason.clash',
  [NotTakenReason.NOT_TAKEN_REASON_LEVEL]: 'epochs.taken.reason.level',
  [NotTakenReason.NOT_TAKEN_REASON_SERIES]: 'epochs.taken.reason.series',
  [NotTakenReason.NOT_TAKEN_REASON_PLAN_CONFIRMED]: 'epochs.taken.reason.confirmed',
};

/** Monday, 4 January 2027: any week names the weekdays. */
const MONDAY = Date.UTC(2027, 0, 4);

/** Why a child does not come along: "am Montag Nachmittag nicht mehr da". */
export function reasonText(i18n: I18n, c: TakenChild): string {
  if (c.state === TakenState.TAKEN_STATE_REMOVED) return i18n.t('epochs.taken.reason.removed');
  if (c.reason === NotTakenReason.NOT_TAKEN_REASON_HALF_DAY) {
    const day = new Intl.DateTimeFormat(i18n.locale(), { weekday: 'long', timeZone: 'UTC' }).format(
      MONDAY + (c.weekday - 1) * 86_400_000,
    );
    return i18n.t(c.afternoon ? 'epochs.taken.reason.afternoon' : 'epochs.taken.reason.morning', { day });
  }
  const key = REASONS[c.reason];
  return key ? i18n.t(key) : '';
}

/** "Mo 13:30–15:10 · Lukas Meier"; the time only with a fixed one. */
export function offeringLine(i18n: I18n, o: TakenOffering): string {
  const time = o.weekday >= 1 ? `${i18n.t(DAYS[o.weekday - 1]!)} ${o.startsAt}–${o.endsAt}` : '';
  return [time || i18n.t('modules.offer.noFixedTime'), o.teacherNames.join(', ')].filter(Boolean).join(' · ');
}

/** The children of an offering who come along or are enrolled, and those who do not. */
export function split(children: readonly TakenChild[]): { in: TakenChild[]; out: TakenChild[] } {
  const isIn = (c: TakenChild) =>
    c.state === TakenState.TAKEN_STATE_LISTED || c.state === TakenState.TAKEN_STATE_ENROLLED;
  return { in: children.filter(isIn), out: children.filter((c) => !isIn(c)) };
}
