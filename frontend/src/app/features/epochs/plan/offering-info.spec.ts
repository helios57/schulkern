import { describe, expect, it } from 'vitest';
import { Enrolment, EnrolmentStatus, GetOfferingInfoResponse } from '../../../../gen/schulkern/epochs/v1/plans';
import { actionOf, planLine, replacedKey, stateOf, weekRows } from './offering-info';

const info = (patch: Partial<GetOfferingInfoResponse>, max = 0): GetOfferingInfoResponse =>
  ({
    clashWith: [],
    warnings: [],
    weeks: [],
    rules: [],
    learningGoals: [],
    offering: { fields: { maxParticipants: max } },
    ...patch,
  }) as unknown as GetOfferingInfoResponse;

describe('offering page', () => {
  it('lists only the filled texts of a week, in the order of the form', () => {
    expect(weekRows(undefined)).toEqual([]);
    expect(weekRows({ topic: 'Messen', input: '', tasks: 'Brett anreissen', handIn: '', timeNeeded: '1 h' })).toEqual([
      { label: 'modules.weeks.topic', text: 'Messen' },
      { label: 'modules.weeks.tasks', text: 'Brett anreissen' },
      { label: 'modules.weeks.time', text: '1 h' },
    ]);
  });

  it('reads the plan line: in the plan, free, or held by another choice', () => {
    const enrolment = Enrolment.fromPartial({ id: 'e', offeringId: 'o', status: 3 });
    expect(planLine(info({ enrolment }))).toBe('in');
    expect(planLine(info({}))).toBe('free');
    expect(
      planLine(
        info({
          clashWith: [{ enrolmentId: 'x', title: 'Theater', weekday: 1, startsAt: '', endsAt: '', goes: false }],
        }),
      ),
    ).toBe('clash');
  });

  it('offers one action: enrol, ask, or enrol anyway with a warning; none when closed or enrolled', () => {
    const warned = { warnings: ['CLASH'] };
    expect(actionOf(info({}), true)).toBe('enrol');
    expect(actionOf(info({}, 8), true)).toBe('ask');
    expect(actionOf(info(warned), true)).toBe('warn');
    expect(actionOf(info(warned, 8), true)).toBe('warn');
    expect(actionOf(info({}), false)).toBe('');
    expect(actionOf(info({ enrolment: Enrolment.fromPartial({ id: 'e', offeringId: 'o', status: 3 }) }), true)).toBe(
      '',
    );
  });

  it('says what became of the replacement that was picked', () => {
    expect(replacedKey(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED)).toBe('plan.info.replace.done');
    expect(replacedKey(EnrolmentStatus.ENROLMENT_STATUS_PENDING)).toBe('plan.info.replace.pending');
    expect(replacedKey(EnrolmentStatus.ENROLMENT_STATUS_REQUESTED)).toBe('plan.info.replace.asked');
    expect(replacedKey(EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED)).toBe('plan.info.replace.waitlisted');
  });

  it('names the state chip of an enrolment', () => {
    expect(stateOf(EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED)).toBe('in');
    expect(stateOf(EnrolmentStatus.ENROLMENT_STATUS_REQUESTED)).toBe('asked');
    expect(stateOf(EnrolmentStatus.ENROLMENT_STATUS_PENDING)).toBe('waiting');
    expect(stateOf(EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED)).toBe('waitlisted');
    expect(stateOf(undefined)).toBe('');
  });
});
