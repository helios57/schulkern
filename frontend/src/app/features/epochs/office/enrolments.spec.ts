import { Candidate, MoveTarget, PlanReminder } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import type { I18n } from '../../../core/i18n/i18n';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  cancelConsequences,
  candidateText,
  canRemind,
  percent,
  placesState,
  remindFigures,
  remindLabel,
  remindRefusal,
  reminderText,
  rulesText,
  targetFull,
  targetSlot,
  targetText,
  underFilled,
} from './enrolments';

const i18n = {
  t: (key: string, params?: Record<string, string | number>) =>
    params ? `${key}(${Object.values(params).join(',')})` : key,
} as unknown as I18n;

const limited = (patch: Partial<Offering>, min = 0): Offering =>
  Offering.fromPartial({ ...patch, fields: { maxParticipants: 8, minParticipants: min } });

describe('the enrolment overview', () => {
  it('names the state of a limited offering', () => {
    const drawn = placesState(limited({ drawn: true, lottery: true, enrolled: 8, waitlisted: 3 }));
    expect(drawn).toMatchObject({ key: 'epochs.enrol.state.drawn', params: { n: 8, w: 3 }, count: 8, max: 8 });
    // Settled without a draw (everyone fitted): enough for all, not a draw result.
    expect(placesState(limited({ drawn: true, enrolled: 5 }))).toMatchObject({
      key: 'epochs.enrol.state.enough',
      count: 5,
    });
    expect(placesState(limited({ requested: 11 }))).toMatchObject({ key: 'epochs.catalog.hint.draw', count: 11 });
    expect(placesState(limited({ enrolled: 1, requested: 1 }, 6))).toMatchObject({
      key: 'epochs.catalog.hint.low',
      tone: 'warn',
    });
    expect(placesState(limited({ requested: 5 }, 2))).toMatchObject({ key: 'epochs.enrol.state.enough', tone: 'ok' });
  });

  it('draws the meter up to full and counts rules', () => {
    expect(percent(4, 8)).toBe(50);
    expect(percent(11, 8)).toBe(100);
    expect(percent(3, 0)).toBe(0);
    expect(rulesText(i18n, 0)).toBe('');
    expect(rulesText(i18n, 1)).toBe('epochs.catalog.rules(1)');
    expect(rulesText(i18n, 2)).toBe('epochs.catalog.rules.many(2)');
  });

  it('labels the students of the picker by what they hold', () => {
    const c = (status: EnrolmentStatus) =>
      Candidate.fromPartial({ name: 'Selina Liechti', className: 'OS 8', status, waitlistPosition: 2 });
    expect(candidateText(i18n, c(EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED))).toBe(
      'epochs.od.who.waitlisted(Selina Liechti,OS 8,2)',
    );
    expect(candidateText(i18n, c(EnrolmentStatus.ENROLMENT_STATUS_PENDING))).toContain('epochs.od.who.pending');
    expect(candidateText(i18n, c(EnrolmentStatus.ENROLMENT_STATUS_UNSPECIFIED))).toContain('epochs.od.who.plain');
  });

  it('notes when a reminder went out and how many coaches were told', () => {
    const sent = { sentOn: { year: 2026, month: 10, day: 6 }, sentAt: '14:02', students: 53, coaches: 0 };
    expect(reminderText(i18n, PlanReminder.fromPartial(sent))).toBe('epochs.enrol.reminded(53,06.10.2026,14:02,0)');
    expect(reminderText(i18n, PlanReminder.fromPartial({ ...sent, coaches: 1 }))).toBe(
      'epochs.enrol.reminded(53,06.10.2026,14:02,1) epochs.enrol.reminded.coaches(53,06.10.2026,14:02,1)',
    );
    expect(reminderText(i18n, PlanReminder.fromPartial({ students: 1 }))).toContain('epochs.enrol.reminded(1,,,0)');
  });

  it('names on the button and in the line what is really sent', () => {
    expect(remindLabel(i18n, 3, 2)).toBe('epochs.enrol.remind(3)');
    expect(remindLabel(i18n, 0, 2)).toBe('epochs.enrol.remind.coaches(2)');
    const only = { sentOn: { year: 2026, month: 10, day: 6 }, sentAt: '14:02', students: 0, coaches: 2 };
    expect(reminderText(i18n, PlanReminder.fromPartial(only))).toBe('epochs.enrol.reminded.only(0,06.10.2026,14:02,2)');
  });

  it('offers the reminder only for an epoch whose window has opened and that is not over, and only with somebody to reach', () => {
    const epoch = (state: EpochState, enrolmentClosed = false) => Epoch.fromPartial({ state, enrolmentClosed });
    expect(canRemind(epoch(EpochState.EPOCH_STATE_ENROLMENT_OPEN), 3, 0)).toBe(true);
    expect(canRemind(epoch(EpochState.EPOCH_STATE_PLANNED, true), 0, 1)).toBe(true);
    expect(canRemind(epoch(EpochState.EPOCH_STATE_RUNNING), 2, 0)).toBe(true);
    expect(canRemind(epoch(EpochState.EPOCH_STATE_ENROLMENT_OPEN), 0, 0)).toBe(false);
    expect(canRemind(epoch(EpochState.EPOCH_STATE_PLANNED), 3, 1)).toBe(false);
    expect(canRemind(epoch(EpochState.EPOCH_STATE_DONE), 3, 1)).toBe(false);
    expect(canRemind(undefined, 3, 1)).toBe(false);
  });

  it('keeps a sent reminder off until the figures change', () => {
    expect(remindFigures('e2', 53, 8)).toBe(remindFigures('e2', 53, 8));
    expect(remindFigures('e2', 53, 8)).not.toBe(remindFigures('e2', 52, 8));
    expect(remindFigures('e2', 53, 8)).not.toBe(remindFigures('e3', 53, 8));
  });

  it('gives each refusal of the reminder its own message', () => {
    const refusal = (message: string) => new GrpcError(GrpcStatus.FAILED_PRECONDITION, message);
    expect(remindRefusal(refusal('epoch_done'))).toBe('epochs.enrol.remind.epochDone');
    expect(remindRefusal(refusal('window_not_open'))).toBe('epochs.enrol.remind.windowNotOpen');
    expect(remindRefusal(refusal('recently_sent'))).toBe('epochs.enrol.remind.recentlySent');
    expect(remindRefusal(refusal('nobody'))).toBe('epochs.enrol.remind.nobody');
    expect(remindRefusal(refusal('other'))).toBe('epochs.enrol.remind.failed');
    expect(remindRefusal(new Error('offline'))).toBe('epochs.enrol.remind.failed');
  });
});

describe('cancel and move (slice 2D.3)', () => {
  const minOnly = (enrolled: number) =>
    Offering.fromPartial({ enrolled, fields: { maxParticipants: 0, minParticipants: 6 } });

  it('measures an offering with only a minimum against it and offers to cancel it while it is under-filled', () => {
    expect(placesState(minOnly(3))).toMatchObject({ key: 'epochs.catalog.hint.low', count: 3, max: 6 });
    expect(underFilled(minOnly(3))).toBe(true);
    expect(placesState(minOnly(6))).toMatchObject({ key: 'epochs.enrol.state.enough', count: 6, max: 6 });
    expect(underFilled(minOnly(6))).toBe(false);
    expect(underFilled(limited({ requested: 11 }))).toBe(false);
  });

  it('names a move target with its time and places, and a full one as full', () => {
    const g2 = MoveTarget.fromPartial({
      title: 'Geografie: Alpen · G2',
      weekday: 2,
      startsAt: '11:00',
      endsAt: '12:00',
      enrolled: 5,
      maxParticipants: 8,
    });
    expect(targetSlot(i18n, g2)).toBe('modules.day.2 11:00–12:00');
    expect(targetText(i18n, g2)).toBe(
      'epochs.od.move.target(Geografie: Alpen · G2,modules.day.2 11:00–12:00,epochs.od.move.places(5,8))',
    );
    expect(targetFull(g2)).toBe(false);
    const full = { ...g2, enrolled: 8 };
    expect(targetFull(full)).toBe(true);
    expect(targetText(i18n, full)).toContain('epochs.od.move.full');
    const open = MoveTarget.fromPartial({ title: 'Zeichnen', weekday: 0, enrolled: 2 });
    expect(targetSlot(i18n, open)).toBe('modules.offer.noFixedTime');
    expect(targetText(i18n, open)).toContain('epochs.od.move.confirmed(2)');
    expect(targetFull(open)).toBe(false);
  });

  it('lists the consequences of a cancel', () => {
    expect(cancelConsequences(i18n, 3, 'Di 13:30–14:30', 'Ruth Ammann')).toEqual([
      'epochs.cancel.enrolments(3)',
      'epochs.cancel.window(Di 13:30–14:30)',
      'epochs.cancel.told(Ruth Ammann)',
      'epochs.cancel.visible',
    ]);
    expect(cancelConsequences(i18n, 1, 'x', 'y')[0]).toBe('epochs.cancel.enrolments.one');
    expect(cancelConsequences(i18n, 0, 'x', 'Ruth Ammann')).toEqual([
      'epochs.cancel.toldTeachers(Ruth Ammann)',
      'epochs.cancel.visible',
    ]);
  });
});
