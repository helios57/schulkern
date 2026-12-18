import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { actsAsOffice, unlockManyFailure } from './grid-unlock-several';

describe('the refusals of an unlock for several students', () => {
  it('says that a student who is not a coachee refuses the whole call', () => {
    expect(unlockManyFailure(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'))).toBe('epochs.unlockMany.denied');
  });

  it('says to the office that a student is not enrolled', () => {
    expect(unlockManyFailure(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'), true)).toBe(
      'epochs.unlockMany.deniedOffice',
    );
  });

  it('names the way forward for each precondition', () => {
    const refused = (message: string) => new GrpcError(GrpcStatus.FAILED_PRECONDITION, message);
    expect(unlockManyFailure(refused('year_over'))).toBe('epochs.unlockMany.yearOver');
    expect(unlockManyFailure(refused('grid_not_unlockable'))).toBe('epochs.unlockMany.notUnlockable');
    expect(unlockManyFailure(refused('other'))).toBe('epochs.unlockMany.failed');
  });

  it('says that it did not work for anything else', () => {
    expect(unlockManyFailure(new Error('network'))).toBe('epochs.unlockMany.failed');
  });
});

describe('who acts as the office in an unlock', () => {
  it('follows the roles, not the chosen view', () => {
    expect(actsAsOffice([Role.ROLE_SECRETARY])).toBe(true);
    expect(actsAsOffice([Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN])).toBe(true);
    expect(actsAsOffice([Role.ROLE_TEACHER])).toBe(false);
    expect(actsAsOffice([])).toBe(false);
  });
});
