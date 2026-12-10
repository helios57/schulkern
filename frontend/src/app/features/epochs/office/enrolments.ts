import { GrpcError, GrpcStatus } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Candidate, MoveTarget, PlanReminder } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';
import { DAYS } from '../teacher/offering-labels';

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
  const limit = o.fields?.maxParticipants ?? 0;
  const min = o.fields?.minParticipants ?? 0;
  // The meter of an offering with only a minimum runs against the minimum (slice 2D.3: *3 / 6*).
  const max = limit > 0 ? limit : min;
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
  if (limit > 0 && o.requested > limit) {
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

/** An offering below its minimum (*Unter Mindestgrösse*): the overview offers to cancel it (UJ-17.S40). */
export function underFilled(o: Offering): boolean {
  return placesState(o).key === 'epochs.catalog.hint.low';
}

/** "Di 11:00–12:00", or "Ohne feste Zeit". */
export function targetSlot(i18n: I18n, t: MoveTarget): string {
  if (t.weekday < 1 || t.weekday > 5) return i18n.t('modules.offer.noFixedTime');
  return `${i18n.t(DAYS[t.weekday - 1]!)} ${t.startsAt}–${t.endsAt}`;
}

/** A target has no free place for a move. */
export function targetFull(t: MoveTarget): boolean {
  return t.maxParticipants > 0 && t.enrolled >= t.maxParticipants;
}

/** "Geografie: Alpen · G2 · Di 11:00–12:00 (5 von 8)" in the move picker; "(voll)" for a full one. */
export function targetText(i18n: I18n, t: MoveTarget): string {
  const places = targetFull(t)
    ? i18n.t('epochs.od.move.full')
    : t.maxParticipants > 0
      ? i18n.t('epochs.od.move.places', { n: t.enrolled, max: t.maxParticipants })
      : i18n.t('epochs.od.move.confirmed', { n: t.enrolled });
  return i18n.t('epochs.od.move.target', { title: t.title, slot: targetSlot(i18n, t), places });
}

/** What a cancel does, as the confirmation lists it (UJ-17.S40): the enrolments, the window, who is told. */
export function cancelConsequences(i18n: I18n, enrolments: number, slot: string, teachers: string): string[] {
  const lines: string[] = [];
  if (enrolments > 0) {
    lines.push(
      enrolments === 1 ? i18n.t('epochs.cancel.enrolments.one') : i18n.t('epochs.cancel.enrolments', { n: enrolments }),
      i18n.t('epochs.cancel.window', { slot }),
      i18n.t('epochs.cancel.told', { teachers }),
    );
  } else {
    lines.push(i18n.t('epochs.cancel.toldTeachers', { teachers }));
  }
  lines.push(i18n.t('epochs.cancel.visible'));
  return lines;
}
