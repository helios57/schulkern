import { describe, expect, it } from 'vitest';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { DecisionList, firstName, isWaiting } from './decisions';

const item = (id: string, status = EnrolmentStatus.ENROLMENT_STATUS_PENDING): PendingEnrolment =>
  ({ enrolmentId: id, status, warnings: [], rules: [] }) as unknown as PendingEnrolment;

describe('DecisionList', () => {
  it('lists the waiting ones and counts them', () => {
    const l = new DecisionList();
    l.merge([item('a'), item('b')]);
    expect(l.items().map((i) => i.enrolmentId)).toEqual(['a', 'b']);
    expect(l.waiting()).toBe(2);
  });

  it('keeps a decided card in place when the list loads again, and drops one decided elsewhere', () => {
    const l = new DecisionList();
    l.merge([item('a'), item('b'), item('c')]);
    l.decided(item('a', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED));
    expect(l.waiting()).toBe(2);
    // a left the server's list (decided here), b was decided elsewhere, d is new.
    l.merge([item('c'), item('d')]);
    expect(l.items().map((i) => i.enrolmentId)).toEqual(['a', 'c', 'd']);
    expect(isWaiting(l.items()[0])).toBe(false);
  });
});

describe('names', () => {
  it('takes the first name', () => {
    expect(firstName('Elin Bucher')).toBe('Elin');
  });
});
