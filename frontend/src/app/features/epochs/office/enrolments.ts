import { GrpcError, GrpcStatus } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Candidate, PlanReminder } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';

/** The state of a limited offering in the overview: after the draw, before it, too few, or enough. */
export interface PlacesState {
  key: I18nKey;
  params: Record<string, number>;
  tone: ChipTone;
  icon: IconName;
  /** The meter's numbers: confirmed after the draw, else the requests, against the maximum. */
  count: number;
  max: number;
}

export function placesState(o: Offering): PlacesState {
  const max = o.fields?.maxParticipants ?? 0;
  const min = o.fields?.minParticipants ?? 0;
  // A draw run decided the places. A limited offering whose requests fit them is settled at the close without
  // a draw and reads as enough for all.
  if (o.drawn && o.lottery) {
    return {
      key: 'epochs.enrol.state.drawn',
      params: { n: o.enrolled, w: o.waitlisted },
      tone: 'ok',
      icon: 'check',
      count: o.enrolled,
      max,
    };
  }
  const asked = o.enrolled + o.requested;
  if (o.requested > max) {
    return { key: 'epochs.catalog.hint.draw', params: {}, tone: 'accent', icon: 'clock', count: asked, max };
  }
  if (min > 0 && asked < min) {
    return { key: 'epochs.catalog.hint.low', params: {}, tone: 'warn', icon: 'alert', count: asked, max };
  }
  return { key: 'epochs.enrol.state.enough', params: {}, tone: 'ok', icon: 'check', count: asked, max };
}

/** The meter's width in percent, at most 100. */
export function percent(count: number, max: number): number {
  return max > 0 ? Math.min(100, Math.round((100 * count) / max)) : 0;
}

/** "1 Regel" / "3 Regeln"; empty for none. */
export function rulesText(i18n: I18n, n: number): string {
  if (n <= 0) return '';
  return i18n.t(n === 1 ? 'epochs.catalog.rules' : 'epochs.catalog.rules.many', { n });
}

/** A student in the picker: the name and class, and the place on the waitlist or the wait for a decision. */
export function candidateText(i18n: I18n, c: Candidate): string {
  const params = { name: c.name, class: c.className, n: c.waitlistPosition };
  if (c.status === EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED) return i18n.t('epochs.od.who.waitlisted', params);
  if (c.status === EnrolmentStatus.ENROLMENT_STATUS_PENDING) return i18n.t('epochs.od.who.pending', params);
  return i18n.t('epochs.od.who.plain', params);
}

/** "Neutrale Erinnerung an 3 Lernende gesendet, 06.10.2026, 14:02. 1 Coach …": the line under the plans. */
export function reminderText(i18n: I18n, r: PlanReminder): string {
  const d = r.sentOn;
  const two = (n: number) => String(n).padStart(2, '0');
  const params = {
    n: r.students,
    date: d ? `${two(d.day)}.${two(d.month)}.${d.year}` : '',
    time: r.sentAt,
    c: r.coaches,
  };
  if (r.students === 0) return i18n.t('epochs.enrol.reminded.only', params);
  const first = i18n.t('epochs.enrol.reminded', params);
  return r.coaches > 0 ? `${first} ${i18n.t('epochs.enrol.reminded.coaches', params)}` : first;
}

/**
 * Whether the reminder can go out: the epoch's window has opened and the epoch is not over (the server refuses any
 * other), and the server's count says somebody is reached.
 */
export function canRemind(epoch: Epoch | undefined, students: number, coaches: number): boolean {
  if (!epoch || epoch.state === EpochState.EPOCH_STATE_DONE) return false;
  if (epoch.state === EpochState.EPOCH_STATE_PLANNED && !epoch.enrolmentClosed) return false;
  return students + coaches > 0;
}

/** The figures a reminder was sent for: the same epoch and the same counts say there is nothing new to remind. */
export function remindFigures(epochId: string, students: number, coaches: number): string {
  return `${epochId}:${students}:${coaches}`;
}

/** The button names what is sent: the students, or (with none to reach) only the coaches. */
export function remindLabel(i18n: I18n, students: number, coaches: number): string {
  return students > 0
    ? i18n.t('epochs.enrol.remind', { n: students })
    : i18n.t('epochs.enrol.remind.coaches', { c: coaches });
}

/** The refusals of the reminder have their own message; anything else is the general one. */
export function remindRefusal(error: unknown): I18nKey {
  if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) {
    switch (error.message) {
      case 'epoch_done':
        return 'epochs.enrol.remind.epochDone';
      case 'window_not_open':
        return 'epochs.enrol.remind.windowNotOpen';
      case 'recently_sent':
        return 'epochs.enrol.remind.recentlySent';
      case 'nobody':
        return 'epochs.enrol.remind.nobody';
    }
  }
  return 'epochs.enrol.remind.failed';
}
