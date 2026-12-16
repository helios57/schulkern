import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { unlockManyFailure } from './grid-unlock-several';

describe('the refusals of an unlock for several students', () => {
  it('says that a student who is not a coachee refuses the whole call', () => {
    expect(unlockManyFailure(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'))).toBe('epochs.unlockMany.denied');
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
